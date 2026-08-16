//go:build windows

package ui

import (
	"encoding/json"
	"fmt"

	"github.com/alexm/vela/internal/win"
)

// bridgeScript is injected before any page script runs. It is the only channel
// between the interface and the core: the interface can call named methods and
// subscribe to named events, and nothing else.
const bridgeScript = `
(function () {
  if (window.vela) return;
  var pending = new Map();
  var listeners = new Map();
  var seq = 0;

  window.__vela = {
    _resolve: function (id, ok, payload) {
      var p = pending.get(id);
      if (!p) return;
      pending.delete(id);
      if (ok) p.resolve(payload);
      else p.reject(new Error((payload && payload.message) || 'request failed'));
    },
    _event: function (name, payload) {
      var fns = listeners.get(name);
      if (!fns) return;
      fns.slice().forEach(function (fn) {
        try { fn(payload); } catch (e) { console.error('vela event handler', name, e); }
      });
    }
  };

  window.vela = {
    call: function (method, params) {
      var id = 'c' + (++seq);
      return new Promise(function (resolve, reject) {
        pending.set(id, { resolve: resolve, reject: reject });
        window.chrome.webview.postMessage(JSON.stringify({
          id: id, method: method, params: params === undefined ? null : params
        }));
      });
    },
    notify: function (method, params) {
      window.chrome.webview.postMessage(JSON.stringify({
        method: method, params: params === undefined ? null : params
      }));
    },
    on: function (name, fn) {
      var fns = listeners.get(name) || [];
      fns.push(fn);
      listeners.set(name, fns);
      return function () {
        var cur = listeners.get(name) || [];
        var i = cur.indexOf(fn);
        if (i >= 0) cur.splice(i, 1);
      };
    }
  };
})();
`

type bridgeRequest struct {
	ID     string          `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

// onMessage runs on the UI thread. Work is handed to a goroutine so a slow
// handler can never freeze the panel, and the reply is posted back to the UI
// thread because Eval is not thread-safe.
func (p *Popup) onMessage(raw string) {
	var req bridgeRequest
	if err := json.Unmarshal([]byte(raw), &req); err != nil {
		p.logError("bridge.malformed_message", err)
		return
	}
	if req.Method == "" {
		return
	}

	// Panel geometry is owned by the host, not the page, so it is handled here
	// rather than passed to the application handler.
	if req.Method == "panel.resize" {
		var body struct {
			Height float64 `json:"height"`
		}
		if err := json.Unmarshal(req.Params, &body); err == nil {
			p.resizeTo(int32(body.Height))
		}
		if req.ID != "" {
			p.reply(req.ID, true, nil)
		}
		return
	}
	if req.Method == "panel.hide" {
		p.Hide()
		if req.ID != "" {
			p.reply(req.ID, true, nil)
		}
		return
	}
	if req.Method == "panel.drag" {
		win.BeginDrag(p.window.Hwnd)
		return
	}

	handler := p.opts.Handler
	if handler == nil {
		if req.ID != "" {
			p.reply(req.ID, false, map[string]string{"message": "no handler installed"})
		}
		return
	}

	go func() {
		defer func() {
			// A panic inside a handler must degrade to an error in the panel,
			// not take down the process the user relies on.
			if r := recover(); r != nil {
				p.logError("bridge.handler_panic", fmt.Errorf("%v", r))
				if req.ID != "" {
					p.reply(req.ID, false, map[string]string{"message": "internal error"})
				}
			}
		}()
		result, err := handler(req.Method, req.Params)
		if req.ID == "" {
			if err != nil {
				p.logError("bridge.notify_failed", err)
			}
			return
		}
		if err != nil {
			p.reply(req.ID, false, map[string]string{"message": err.Error()})
			return
		}
		p.reply(req.ID, true, result)
	}()
}

func (p *Popup) reply(id string, ok bool, payload any) {
	idJSON, err := json.Marshal(id)
	if err != nil {
		return
	}
	payloadJSON, err := json.Marshal(payload)
	if err != nil {
		payloadJSON = []byte("null")
	}
	okLiteral := "false"
	if ok {
		okLiteral = "true"
	}
	p.eval(fmt.Sprintf("window.__vela._resolve(%s,%s,%s);", idJSON, okLiteral, payloadJSON))
}

// Emit pushes an event to the interface. Safe to call from any goroutine.
func (p *Popup) Emit(name string, payload any) {
	nameJSON, err := json.Marshal(name)
	if err != nil {
		return
	}
	payloadJSON, err := json.Marshal(payload)
	if err != nil {
		payloadJSON = []byte("null")
	}
	p.eval(fmt.Sprintf("window.__vela._event(%s,%s);", nameJSON, payloadJSON))
}

func (p *Popup) eval(script string) {
	win.PostDispatch(func() {
		p.mu.Lock()
		ready := p.ready
		p.mu.Unlock()
		if !ready || p.chromium == nil {
			return
		}
		p.chromium.Eval(script)
	})
}

// MarkReady is called once the document has loaded and the bridge is live.
func (p *Popup) MarkReady() {
	p.mu.Lock()
	p.ready = true
	p.mu.Unlock()
}

func (p *Popup) logError(event string, err error) {
	if p.opts.Log != nil {
		p.opts.Log.Error(event, err, nil)
	}
}
