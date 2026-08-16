/* Vela panel controller.
 *
 * This layer only presents. Every fact it shows comes from the core over the
 * bridge, and nothing here decides whether an action is safe or whether it
 * succeeded — that lives in Go, where it can be verified.
 */
(function () {
  'use strict';

  var $ = function (id) { return document.getElementById(id); };
  var root = document.documentElement;
  var body = document.body;

  var el = {
    panel: $('panel'), chrome: $('chrome'), chromeTitle: $('chromeTitle'),
    content: $('content'), input: $('input'), field: $('field'),
    hotkeyHint: $('hotkeyHint'), stateText: $('stateText'), stateHint: $('stateHint'),
    thinkingTitle: $('thinkingTitle'), thinkingDetail: $('thinkingDetail'), thinkingEcho: $('thinkingEcho'),
    resultBadge: $('resultBadge'), resultTitle: $('resultTitle'),
    resultMessage: $('resultMessage'), resultDetail: $('resultDetail'),
    resultPlan: $('resultPlan'), resultNotice: $('resultNotice'),
    resultFound: $('resultFound'),
    resultActions: $('resultActions'),
    modelSummary: $('modelSummary'), modelSpecs: $('modelSpecs'),
    modelWhy: $('modelWhy'), modelReasons: $('modelReasons'), modelNotice: $('modelNotice'),
    diagSpecs: $('diagSpecs'), diagNotice: $('diagNotice'),
    settingsNotice: $('settingsNotice'),
    drop: $('drop'), dropLabel: $('dropLabel')
  };

  var state = { view: 'home', settings: null, capability: null, boot: null, busy: false };

  /* ---------------------------------------------------------- language -- */

  // Replaced at boot with a table for the Windows display language. Until then
  // the markup's own English is what shows, so nothing is ever blank.
  var t = window.VelaStrings.forLocale('en');

  function applyLanguage(locale) {
    t = window.VelaStrings.forLocale(locale);
    document.documentElement.setAttribute('lang', String(locale || 'en').split('-')[0]);

    document.querySelectorAll('[data-i18n]').forEach(function (node) {
      node.textContent = t(node.getAttribute('data-i18n'));
    });
    document.querySelectorAll('[data-i18n-placeholder]').forEach(function (node) {
      node.setAttribute('placeholder', t(node.getAttribute('data-i18n-placeholder')));
    });
    // Sub-labels are positional rather than tagged, so they are set here.
    updateHotkeyHint();
  }

  /* ----------------------------------------------------------- plumbing -- */

  function call(method, params) {
    if (!window.vela) return Promise.reject(new Error('bridge unavailable'));
    return window.vela.call(method, params);
  }

  function setView(view) {
    if (state.view === view) return;
    state.view = view;
    root.setAttribute('data-view', view);
    el.chromeTitle.textContent = titleFor(view);
    measure();
    if (view === 'home') focusInput();
  }

  function titleFor(view) {
    var keys = { model: 'view.model', settings: 'view.settings', rules: 'view.rules',
                 history: 'view.history', diagnostics: 'view.diagnostics' };
    return keys[view] ? t(keys[view]) : '';
  }

  /* The panel is exactly as tall as its content: the host owns the window, so
     we measure and tell it, rather than guessing a fixed height per view. */
  var lastHeight = 0;
  function measure() {
    var view = document.querySelector('.view[data-view="' + state.view + '"]');
    if (!view) return;
    var styles = getComputedStyle(el.content);
    var h = Math.ceil(
      el.chrome.offsetHeight +
      view.getBoundingClientRect().height +
      parseFloat(styles.paddingTop) +
      parseFloat(styles.paddingBottom)
    );
    if (Math.abs(h - lastHeight) < 2) return;
    lastHeight = h;
    call('panel.resize', { height: h }).catch(function () {});
  }

  if (window.ResizeObserver) {
    var ro = new ResizeObserver(function () { measure(); });
    ro.observe(el.content);
  }

  function focusInput() {
    window.setTimeout(function () { el.input.focus({ preventScroll: true }); }, 20);
  }

  /* -------------------------------------------------------------- input -- */

  function autosize() {
    el.input.style.height = 'auto';
    el.input.style.height = Math.min(el.input.scrollHeight, 168) + 'px';
    measure();
  }

  el.input.addEventListener('input', autosize);

  el.input.addEventListener('keydown', function (e) {
    if (e.key === 'Enter' && !e.shiftKey) {
      e.preventDefault();
      submit();
    }
  });

  document.addEventListener('keydown', function (e) {
    if (e.key !== 'Escape') return;
    e.preventDefault();
    // Escape steps back through the interaction before it dismisses the panel:
    // clear the field, leave a secondary view, then close.
    if (state.view !== 'home') { setView('home'); return; }
    if (el.input.value) { el.input.value = ''; autosize(); return; }
    dismiss();
  });

  function dismiss() { call('panel.hide').catch(function () {}); }

  $('btnClose').addEventListener('click', dismiss);
  $('btnSettings').addEventListener('click', function () {
    setView(state.view === 'settings' ? 'home' : 'settings');
  });

  /* The window has no title bar, so the chrome strip is the drag handle. */
  el.chrome.addEventListener('mousedown', function (e) {
    if (e.button !== 0 || e.target.closest('button')) return;
    window.vela.notify('panel.drag');
  });

  /* ------------------------------------------------------------ request -- */

  function submit() {
    var text = el.input.value.trim();
    if (!text || state.busy) return;

    state.busy = true;
    el.thinkingEcho.textContent = text;
    el.thinkingTitle.textContent = t('thinking.title');
    el.thinkingDetail.textContent = t('thinking.detail');
    setView('thinking');

    // The panel must not vanish under a request in flight.
    window.vela.notify('panel.busy', { busy: true });

    call('request.submit', { text: text })
      .then(function (res) { showResult(res); })
      .catch(function (err) {
        showResult({ status: 'error', title: "Couldn't complete this.",
                     message: err && err.message ? err.message : 'Unknown error.' });
      })
      .then(function () {
        state.busy = false;
        window.vela.notify('panel.busy', { busy: false });
      });
  }

  function showResult(res) {
    res = res || {};
    var tone = res.status === 'ok' ? 'ok' : (res.status === 'error' ? 'err' : 'warn');
    el.resultBadge.setAttribute('data-tone', tone);
    el.resultTitle.textContent = res.title || (tone === 'ok' ? 'Done' : "Couldn't complete this.");
    el.resultMessage.textContent = res.message || '';

    // A limit the user has to know about goes where they are already reading,
    // not into a collapsed details block they will never open.
    el.resultNotice.textContent = res.notice || '';
    el.resultNotice.hidden = !res.notice;

    // What validation had to correct is shown, not swallowed: a silently
    // repaired reading is how a misread request reaches an action.
    var lines = [];
    if (res.warnings && res.warnings.length) {
      lines.push('Adjusted: ' + res.warnings.join('; '));
    }
    if (res.intent) {
      lines.push(JSON.stringify(res.intent, function (k, v) {
        return k === 'warnings' ? undefined : v;
      }, 2));
    }
    if (res.elapsed_ms) {
      lines.push('Local AI answered in ' + (res.elapsed_ms / 1000).toFixed(1) + 's');
    }
    if (res.detail) lines.unshift(res.detail);

    if (lines.length) {
      el.resultDetail.textContent = lines.join('\n\n');
      el.resultDetail.hidden = false;
    } else {
      el.resultDetail.hidden = true;
    }

    renderResult(res.result);
    renderPlan(res.plan);

    el.resultActions.innerHTML = '';
    if (res.confirm_token) {
      // Nothing has been written yet. These two buttons are the decision.
      addAction(t(res.intent && res.intent.intent === 'LAUNCH_APP'
                 ? 'action.doOpen' : 'action.confirm'), function () {
        call('plan.confirm', { token: res.confirm_token })
          .then(showResult)
          .catch(function (err) {
            showResult({ status: 'error', title: t('action.failed'),
                         message: err && err.message ? err.message : '' });
          });
      }, true);
      addAction(t('action.cancel'), function () {
        call('plan.cancel').then(function (r) {
          showResult({ status: 'warn', title: t('action.cancelled'),
                       message: r && r.message ? r.message : '' });
        });
      });
    } else if (res.action === 'setup_model') {
      // The request could not be served because the local AI is not installed.
      // Offer the fix rather than leaving the user to find it.
      addAction(t('action.setupAI'), function () { setView('model'); }, true);
      addAction(t('action.back'), function () { setView('home'); });
    } else {
      addAction(t('action.back'), function () { el.input.value = ''; autosize(); setView('home'); }, true);
    }
    setView('result');
  }

  /* What was actually found. Paths are selectable text: the point of finding a
     file is being able to take its location somewhere else. */
  function renderResult(result) {
    el.resultFound.innerHTML = '';
    if (!result || (!result.matches || !result.matches.length) &&
                   (!result.facts || !result.facts.length)) {
      el.resultFound.hidden = true;
      return;
    }

    (result.matches || []).slice(0, 12).forEach(function (m) {
      var row = document.createElement('div');
      row.className = 'found';

      var name = document.createElement('span');
      name.className = 'found-name';
      name.textContent = (m.dir ? '📁 ' : '') + m.name;
      row.appendChild(name);

      var path = document.createElement('span');
      path.className = 'found-path';
      path.textContent = m.path;
      row.appendChild(path);

      // Finding a file is only useful if you can then get to it.
      var actions = document.createElement('span');
      actions.className = 'found-actions';
      actions.appendChild(rowButton(t('action.open'), function (btn) {
        return call('result.open', { path: m.path }).then(function () {
          flash(btn, t('action.opened'));
        });
      }));
      actions.appendChild(rowButton(t('action.copy'), function (btn) {
        return call('result.copy', { path: m.path }).then(function () {
          flash(btn, t('action.copied'));
        });
      }));
      row.appendChild(actions);

      el.resultFound.appendChild(row);
    });

    (result.facts || []).forEach(function (f) {
      var row = document.createElement('div');
      row.className = 'found';
      var label = document.createElement('span');
      label.className = 'found-name';
      label.textContent = f.label;
      row.appendChild(label);
      var value = document.createElement('span');
      value.className = 'found-path';
      value.textContent = f.value;
      row.appendChild(value);
      el.resultFound.appendChild(row);
    });

    if (result.notes && result.notes.length) {
      var note = document.createElement('p');
      note.className = 'footnote';
      // Notes carry things like "12 folders could not be opened", which is the
      // difference between "not there" and "not allowed to look".
      note.textContent = result.notes.join(' ');
      el.resultFound.appendChild(note);
    }
    el.resultFound.hidden = false;
  }

  function rowButton(label, run) {
    var b = document.createElement('button');
    b.type = 'button';
    b.className = 'row-btn';
    b.textContent = label;
    b.addEventListener('click', function () {
      b.disabled = true;
      run(b).catch(function () {
        flash(b, t('action.failed'));
      }).then(function () { b.disabled = false; });
    });
    return b;
  }

  /* Confirmation lands on the button that was pressed. A message elsewhere
     makes the user hunt for the answer to "did that work?". */
  function flash(button, text) {
    var original = button.getAttribute('data-label') || button.textContent;
    button.setAttribute('data-label', original);
    button.textContent = text;
    window.setTimeout(function () { button.textContent = original; }, 1400);
  }

  /* The step list from the specification: shown for real plans, withheld for
     trivial ones. A one-step lookup does not need a progress display. */
  function renderPlan(plan) {
    el.resultPlan.innerHTML = '';
    if (!plan || !plan.steps || plan.steps.length === 0) {
      el.resultPlan.hidden = true;
      return;
    }
    // Mirrors planner.Plan.Trivial: one safe step is just an action.
    var trivial = plan.steps.length <= 1 && !plan.needs_confirmation;
    if (trivial) {
      el.resultPlan.hidden = true;
      return;
    }

    plan.steps.forEach(function (step) {
      var row = document.createElement('div');
      row.className = 'plan-step';
      row.setAttribute('data-state', step.state || 'pending');

      var mark = document.createElement('span');
      mark.className = 'plan-mark';
      row.appendChild(mark);

      var label = document.createElement('span');
      label.className = 'plan-label';
      label.textContent = step.label;
      row.appendChild(label);

      // A step that will stop and ask says so where the eye already is.
      if (step.confirm) {
        var flag = document.createElement('span');
        flag.className = 'plan-flag';
        flag.setAttribute('data-risk', step.risk);
        flag.textContent = 'asks first';
        row.appendChild(flag);
      }
      el.resultPlan.appendChild(row);
    });
    el.resultPlan.hidden = false;
  }

  function addAction(label, onClick, primary) {
    var b = document.createElement('button');
    b.type = 'button';
    b.className = 'btn' + (primary ? ' primary' : '');
    b.textContent = label;
    b.addEventListener('click', onClick);
    el.resultActions.appendChild(b);
    return b;
  }

  /* --------------------------------------------------------- drag & drop -- */

  var dragDepth = 0;
  window.addEventListener('dragenter', function (e) {
    e.preventDefault();
    dragDepth++;
    body.classList.add('dropping');
  });
  window.addEventListener('dragover', function (e) { e.preventDefault(); });
  window.addEventListener('dragleave', function (e) {
    e.preventDefault();
    dragDepth = Math.max(0, dragDepth - 1);
    if (dragDepth === 0) body.classList.remove('dropping');
  });
  window.addEventListener('drop', function (e) {
    e.preventDefault();
    dragDepth = 0;
    body.classList.remove('dropping');

    var files = e.dataTransfer && e.dataTransfer.files;
    if (!files || !files.length) return;
    var names = [];
    for (var i = 0; i < files.length && i < 5; i++) names.push(files[i].name);

    setView('home');
    // The interface can name what was dropped, but resolving it to a real path
    // on disk needs the host, so nothing is claimed here beyond the name.
    el.input.value = (el.input.value ? el.input.value.trim() + ' ' : '') + names.join(', ');
    autosize();
    focusInput();
  });

  /* ----------------------------------------------------------- settings -- */

  function bindSwitch(id, key) {
    var node = $(id);
    node.addEventListener('click', function () {
      var next = node.getAttribute('aria-checked') !== 'true';
      node.setAttribute('aria-checked', String(next));
      var patch = {};
      patch[key] = next;
      saveSettings(patch, function () {
        node.setAttribute('aria-checked', String(!next));
      });
    });
    return node;
  }

  var switches = {
    reduce_motion: bindSwitch('setReduceMotion', 'reduce_motion'),
    high_contrast: bindSwitch("setHighContrast", "high_contrast"),
    hide_on_blur: bindSwitch("setHideOnBlur", "hide_on_blur"),
    launch_on_startup: bindSwitch('setLaunchStartup', 'launch_on_startup'),
    keep_loaded: bindSwitch('setKeepLoaded', 'keep_loaded'),
    low_memory_mode: bindSwitch('setLowMemory', 'low_memory_mode'),
    store_history: bindSwitch('setStoreHistory', 'store_history')
  };

  var appearanceButtons = Array.prototype.slice.call(
    document.querySelectorAll(".segmented button[data-appearance]"));
  appearanceButtons.forEach(function (btn) {
    btn.addEventListener("click", function () {
      var choice = btn.getAttribute("data-appearance");
      setAppearanceChecked(choice);
      saveSettings({ appearance: choice });
    });
  });

  function setAppearanceChecked(choice) {
    appearanceButtons.forEach(function (b) {
      b.setAttribute("aria-checked",
        String(b.getAttribute("data-appearance") === choice));
    });
  }

  var hotkeyInput = $("setHotkey");
  hotkeyInput.addEventListener('change', function () {
    saveSettings({ hotkey: hotkeyInput.value.trim() }, function () {
      hotkeyInput.value = state.settings ? state.settings.hotkey : '';
    });
  });

  function saveSettings(patch, revert) {
    notice(el.settingsNotice, null);
    call('settings.update', patch)
      .then(function (cfg) {
        applySettings(cfg);
        if (patch.low_memory_mode !== undefined) refreshCapability();
      })
      .catch(function (err) {
        if (revert) revert();
        notice(el.settingsNotice, err && err.message ? err.message : 'Could not save.');
      });
  }

  function applySettings(cfg) {
    if (!cfg) return;
    state.settings = cfg;
    body.classList.toggle('reduce-motion', !!cfg.reduce_motion);
    body.classList.toggle('contrast', !!cfg.high_contrast);
    switches.reduce_motion.setAttribute('aria-checked', String(!!cfg.reduce_motion));
    switches.high_contrast.setAttribute("aria-checked", String(!!cfg.high_contrast));
    switches.hide_on_blur.setAttribute("aria-checked", String(!!cfg.hide_on_blur));
    switches.launch_on_startup.setAttribute('aria-checked', String(!!cfg.launch_on_startup));
    setAppearanceChecked(cfg.appearance || "system");
    switches.keep_loaded.setAttribute('aria-checked', String(!!(cfg.model && cfg.model.keep_loaded)));
    switches.low_memory_mode.setAttribute('aria-checked', String(!!(cfg.model && cfg.model.low_memory_mode)));
    switches.store_history.setAttribute('aria-checked', String(!!(cfg.privacy && cfg.privacy.store_history)));
    if (document.activeElement !== hotkeyInput) hotkeyInput.value = cfg.hotkey || '';
    updateHotkeyHint();
  }

  function updateHotkeyHint() {
    var boot = state.boot;
    if (!boot) return;
    var label = (state.settings && state.settings.hotkey) || boot.hotkey;
    el.hotkeyHint.textContent = boot.hotkey_bound
      ? t('home.hotkey', { key: label.replace(/\+/g, ' + ') })
      : t('home.hotkeyTaken', { key: label });
  }

  function notice(node, message, tone) {
    if (!message) { node.hidden = true; node.textContent = ''; return; }
    node.hidden = false;
    node.textContent = message;
    if (tone) node.setAttribute('data-tone', tone); else node.removeAttribute('data-tone');
    measure();
  }

  $('btnShortcut').addEventListener('click', function () {
    var b = $('btnShortcut');
    b.disabled = true;
    call('app.create_shortcut').then(function (r) {
      var places = (r && r.created) ? r.created.join(' and ') : 'your desktop';
      notice(el.settingsNotice, 'Added to ' + places + '.', 'ok');
    }).catch(function (err) {
      notice(el.settingsNotice,
        err && err.message ? err.message : 'Could not create the shortcut.');
    }).then(function () { b.disabled = false; });
  });

  /* -------------------------------------------------------------- state -- */

  var toneForState = {
    READY: 'ok', COMPLETED: 'ok',
    FAILED: 'err',
    WAITING_FOR_CONFIRMATION: 'warn', CANCELLED: 'warn', FALLBACK: 'warn'
  };

  var friendlyState = {
    STARTING: 'Starting', DETECTING_HARDWARE: 'Reading your hardware',
    SELECTING_MODEL: 'Choosing your AI', DOWNLOADING_MODEL: 'Downloading AI',
    VERIFYING_MODEL: 'Verifying AI', LOADING_MODEL: 'Preparing AI',
    READY: 'Ready', THINKING: 'Thinking', PLANNING: 'Preparing actions',
    GUARDRAIL_CHECK: 'Checking safety', WAITING_FOR_CONFIRMATION: 'Waiting for you',
    EXECUTING: 'Working', VERIFYING: 'Verifying', COMPLETED: 'Done',
    FAILED: 'Something went wrong', FALLBACK: 'Switching AI', CANCELLED: 'Cancelled'
  };

  function applyState(s) {
    if (!s) return;
    // A detail sentence comes from the core in the user language already; the
    // bare state name is ours to translate.
    el.stateText.textContent = s.detail || t("state." + s.state);
    el.stateHint.querySelector('.dot').setAttribute('data-tone', toneForState[s.state] || 'ai');
  }

  /* --------------------------------------------------------- capability -- */

  function specRow(list, label, value, strong) {
    var dt = document.createElement('dt');
    dt.textContent = label;
    var dd = document.createElement('dd');
    if (strong) {
      var span = document.createElement('span');
      span.className = 'strong';
      span.textContent = value;
      dd.appendChild(span);
    } else {
      dd.textContent = value;
    }
    var wrap = document.createElement('div');
    wrap.className = 'spec';
    wrap.appendChild(dt);
    wrap.appendChild(dd);
    list.appendChild(wrap);
  }

  function applyCapability(cap) {
    state.capability = cap;
    el.modelSpecs.innerHTML = '';
    el.modelReasons.innerHTML = '';

    if (!cap) {
      el.modelSummary.textContent = 'Reading your hardware…';
      el.modelWhy.hidden = true;
      notice(el.modelNotice, null);
      measure();
      return;
    }

    el.modelSummary.textContent = cap.label + ' selected' +
      (cap.gpu_acceleration ? ' · GPU acceleration enabled' : '');

    specRow(el.modelSpecs, 'Processor', cap.cpu, true);
    specRow(el.modelSpecs, 'Cores', cap.cores);
    specRow(el.modelSpecs, 'Memory', cap.ram);
    specRow(el.modelSpecs, 'Graphics', cap.gpu);
    specRow(el.modelSpecs, 'Video memory', cap.vram);
    specRow(el.modelSpecs, 'Storage', cap.storage);
    specRow(el.modelSpecs, 'Windows', cap.os);

    var reasons = (cap.reasons || []).concat(
      ['Memory budget ' + cap.memory_budget_gb + ' GB', cap.threads + ' inference threads']);
    reasons.forEach(function (r) {
      var li = document.createElement('li');
      li.textContent = r;
      el.modelReasons.appendChild(li);
    });
    el.modelWhy.hidden = false;

    if (cap.blockers && cap.blockers.length) {
      notice(el.modelNotice, 'Local AI cannot run yet: ' + cap.blockers.join('; ') + '.');
    } else if (cap.memory_pressure) {
      // Say what is actually going on: the PC is capable, it is just busy.
      notice(el.modelNotice,
        'Your PC is short on free memory right now, so Vela picked a lighter AI. ' +
        'Close a heavy application and it will use a larger one.', 'warn');
    } else {
      notice(el.modelNotice, null);
    }
    measure();
  }

  function refreshCapability() {
    call('app.capability').then(applyCapability).catch(function () {});
  }

  /* ------------------------------------------------------------- model -- */

  var setup = {
    card: $('setupCard'), name: $('setupName'), size: $('setupSize'),
    note: $('setupNote'), source: $('setupSource'), runs: $('setupRuns'),
    meter: $('setupMeter'), fill: $('setupFill'),
    progressText: $('setupProgressText'), eta: $('setupEta'),
    actions: $('setupActions')
  };

  function formatBytes(n) {
    if (!n) return '';
    var gb = n / (1024 * 1024 * 1024);
    if (gb >= 1) return gb.toFixed(1) + ' GB';
    return Math.round(n / (1024 * 1024)) + ' MB';
  }

  function formatRate(bps) {
    if (!bps || bps < 1) return '';
    var mb = bps / (1024 * 1024);
    if (mb >= 1) return mb.toFixed(1) + ' MB/s';
    return Math.round(bps / 1024) + ' KB/s';
  }

  function formatEta(seconds) {
    if (!seconds || seconds <= 0) return '';
    if (seconds < 60) return Math.round(seconds) + 's left';
    var mins = Math.round(seconds / 60);
    if (mins < 60) return mins + ' min left';
    return (mins / 60).toFixed(1) + ' h left';
  }

  // Say what will actually happen. A card that can hold only part of the model
  // still helps, but calling that "accelerated" sets up a disappointment.
  function describeAcceleration(st) {
    if (!st.gpu || !st.gpu_layers) return 'Processor';
    if (st.total_layers && st.gpu_layers < st.total_layers) {
      return 'Graphics card + processor (' + st.gpu_layers + ' of ' +
             st.total_layers + ' layers on the card)';
    }
    return 'Graphics card (fully accelerated)';
  }

  function setupButton(label, method, primary) {
    var b = document.createElement('button');
    b.type = 'button';
    b.className = 'btn' + (primary ? ' primary' : '');
    b.textContent = label;
    b.addEventListener('click', function () {
      b.disabled = true;
      call(method).catch(function (err) {
        b.disabled = false;
        notice(el.modelNotice, err && err.message ? err.message : 'That did not work.');
      });
    });
    setup.actions.appendChild(b);
    return b;
  }

  function applyModelStatus(st) {
    if (!st) return;
    state.model = st;
    setup.actions.innerHTML = '';

    var stage = st.stage;
    var showCard = stage === 'needs_approval' || stage === 'downloading' ||
                   stage === 'verifying' || stage === 'loading' || stage === 'failed';
    setup.card.hidden = !showCard;

    if (stage === 'ready') {
      notice(el.modelNotice, 'AI ready.', 'ok');
      measure();
      return;
    }
    if (stage === 'blocked') {
      notice(el.modelNotice, st.message || 'Local AI unavailable.');
      measure();
      return;
    }
    if (!showCard) { measure(); return; }

    setup.name.textContent = st.model || 'Local AI';
    setup.size.textContent = st.size_bytes ? formatBytes(st.size_bytes) : '';
    // An installed model has nothing to download, so the row that says where it
    // would come from is hidden rather than left to imply otherwise.
    setup.source.parentNode.hidden = !st.source;
    setup.source.textContent = st.source || '';
    setup.runs.textContent = describeAcceleration(st);

    var p = st.progress;
    var showMeter = stage === 'downloading' || stage === 'verifying' || stage === 'loading';
    setup.meter.hidden = !showMeter;
    setup.meter.classList.toggle('indeterminate', showMeter && !p);

    if (stage === 'needs_approval') {
      // Nothing has been fetched at this point. The button is the consent.
      setup.note.textContent = st.message ||
        'We are setting up an AI that suits this PC. Nothing is downloaded until you say so.';
      setupButton(t('action.download'), 'model.install', true);
    } else if (stage === 'downloading') {
      setup.note.textContent = 'Downloading. You can pause and come back to it.';
      if (p) {
        setup.fill.style.width = Math.max(1, Math.min(100, p.percent)).toFixed(1) + '%';
        setup.progressText.textContent =
          formatBytes(p.downloaded) + ' of ' + formatBytes(p.total) +
          (formatRate(p.bytes_per_second) ? '  ·  ' + formatRate(p.bytes_per_second) : '');
        setup.eta.textContent = formatEta(p.remaining_seconds);
      }
      setupButton(t('action.pause'), 'model.cancel');
    } else if (stage === 'verifying') {
      setup.note.textContent = 'Checking the download is exactly what it should be.';
      setup.progressText.textContent = 'Verifying…';
      setup.eta.textContent = '';
    } else if (stage === 'loading') {
      setup.note.textContent = st.installed
        ? 'Already on this PC. Starting it up.'
        : 'Preparing the AI.';
      setup.progressText.textContent = st.detail || 'Loading…';
      setup.eta.textContent = '';
    } else if (stage === 'failed') {
      setup.note.textContent = st.message || 'Something went wrong.';
      setupButton(t('action.retry'), 'model.retry', true);
    }

    notice(el.modelNotice, null);
    measure();
  }

  window.vela.on('model.status', applyModelStatus);

  /* -------------------------------------------------------- diagnostics -- */

  function loadDiagnostics() {
    call('diagnostics.info').then(function (d) {
      el.diagSpecs.innerHTML = '';
      specRow(el.diagSpecs, 'Version', d.version, true);
      specRow(el.diagSpecs, 'State', (friendlyState[d.state.state] || d.state.state) + ' (' + d.state.state + ')');
      specRow(el.diagSpecs, 'Shortcut', d.hotkey + (d.hotkey_bound ? '' : ' — not registered'));
      specRow(el.diagSpecs, 'Window material', d.acrylic ? 'Acrylic (system blur)' : 'Solid fallback');
      specRow(el.diagSpecs, 'Data folder', d.data_dir);
      specRow(el.diagSpecs, 'Logs', d.log_dir);
      if (d.capability && d.capability.warnings && d.capability.warnings.length) {
        notice(el.diagNotice, d.capability.warnings.join(' · '), 'warn');
      } else if (d.repairs && d.repairs.length) {
        notice(el.diagNotice, 'Settings repaired on load: ' + d.repairs.join(', '), 'warn');
      } else {
        notice(el.diagNotice, null);
      }
      measure();
    }).catch(function () {});
  }

  $('btnOpenLogs').addEventListener('click', function () {
    call('diagnostics.open_logs').catch(function (err) {
      notice(el.diagNotice, err && err.message ? err.message : 'Could not open the folder.');
    });
  });

  /* -------------------------------------------------------------- events -- */

  window.vela.on("theme.changed", function (p) {
    if (!p) return;
    applyTheme(p.theme);
    body.classList.toggle("no-acrylic", !p.acrylic);
  });

  function applyTheme(theme) {
    // The window material is chosen by the host; the page only has to match it.
    root.setAttribute("data-theme", theme === "light" ? "light" : "dark");
  }

  window.vela.on("panel.shown", function () {
    body.classList.remove('leaving');
    body.classList.add('shown');
    // A panel whose input cannot act on anything yet is a dead end: send the
    // user to the one thing that actually needs doing.
    if (state.model && state.model.stage === 'needs_approval') setView('model');
    if (state.view === 'home') focusInput();
    measure();
  });

  window.vela.on('panel.hiding', function () {
    body.classList.add('leaving');
    body.classList.remove('shown');
  });

  window.vela.on('panel.hidden', function () {
    body.classList.remove('shown', 'leaving');
    // A dismissed panel returns to a clean slate rather than resuming a
    // half-finished thought the user has already walked away from.
    if (!state.busy) {
      el.input.value = '';
      autosize();
      setView('home');
    }
  });

  window.vela.on('panel.navigate', function (p) {
    if (!p || !p.view) return;
    setView(p.view);
    if (p.view === 'diagnostics') loadDiagnostics();
    if (p.view === 'model') refreshCapability();
  });

  window.vela.on('hardware.ready', function (cap) {
    applyCapability(cap);
    call('app.state').then(applyState).catch(function () {});
  });

  window.vela.on('state.changed', applyState);

  /* --------------------------------------------------------------- boot -- */

  call('app.ready').then(function (boot) {
    state.boot = boot;
    applyLanguage(boot.locale);
    applyTheme(boot.theme);
    body.classList.toggle("no-acrylic", !boot.acrylic);
    applySettings(boot.settings);
    applyState(boot.state);
    applyCapability(boot.capability);
    applyModelStatus(boot.model);
    updateHotkeyHint();
    setView('home');
    root.setAttribute('data-view', 'home');
    measure();
    body.classList.add('shown');
    focusInput();
  }).catch(function (err) {
    el.stateText.textContent = 'Bridge unavailable';
    console.error('vela boot failed', err);
  });
})();
