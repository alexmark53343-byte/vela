//go:build windows

package win

import (
	"fmt"
	"strings"
)

// Hotkey is a parsed global shortcut.
type Hotkey struct {
	Modifiers uint32
	VK        uint32
	Label     string
}

var namedKeys = map[string]uint32{
	"space":  VK_SPACE,
	"enter":  VK_RETURN,
	"escape": VK_ESCAPE,
	"tab":    0x09,
	"f1":     0x70, "f2": 0x71, "f3": 0x72, "f4": 0x73,
	"f5": 0x74, "f6": 0x75, "f7": 0x76, "f8": 0x77,
	"f9": 0x78, "f10": 0x79, "f11": 0x7A, "f12": 0x7B,
}

// ParseHotkey reads shortcuts in the form "Ctrl+Space", "Ctrl+Shift+A",
// "Alt+F2". Modifier order does not matter.
func ParseHotkey(s string) (Hotkey, error) {
	hk := Hotkey{Label: s}
	parts := strings.Split(s, "+")
	if len(parts) == 0 {
		return hk, fmt.Errorf("empty hotkey")
	}
	for _, raw := range parts {
		p := strings.ToLower(strings.TrimSpace(raw))
		switch p {
		case "":
			continue
		case "ctrl", "control":
			hk.Modifiers |= MOD_CONTROL
		case "alt":
			hk.Modifiers |= MOD_ALT
		case "shift":
			hk.Modifiers |= MOD_SHIFT
		case "win", "super", "meta":
			hk.Modifiers |= MOD_WIN
		default:
			if vk, ok := namedKeys[p]; ok {
				hk.VK = vk
				continue
			}
			if len(p) == 1 {
				c := p[0]
				switch {
				case c >= 'a' && c <= 'z':
					hk.VK = uint32(c - 'a' + 'A')
					continue
				case c >= '0' && c <= '9':
					hk.VK = uint32(c)
					continue
				}
			}
			return hk, fmt.Errorf("unrecognised key %q in hotkey %q", raw, s)
		}
	}
	if hk.VK == 0 {
		return hk, fmt.Errorf("hotkey %q has no key", s)
	}
	if hk.Modifiers == 0 {
		return hk, fmt.Errorf("hotkey %q needs at least one modifier", s)
	}
	// MOD_NOREPEAT stops held keys from firing a storm of WM_HOTKEY.
	hk.Modifiers |= MOD_NOREPEAT
	return hk, nil
}

// RegisterHotkey binds the shortcut to hwnd. The window then receives WM_HOTKEY
// with wparam == id.
func RegisterHotkey(hwnd HWND, id int, hk Hotkey) error {
	r, _, err := procRegisterHotKey.Call(uintptr(hwnd), uintptr(id), uintptr(hk.Modifiers), uintptr(hk.VK))
	if r == 0 {
		return fmt.Errorf("RegisterHotKey(%s): %w", hk.Label, err)
	}
	return nil
}

// UnregisterHotkey releases a previously bound shortcut.
func UnregisterHotkey(hwnd HWND, id int) {
	procUnregisterHotKey.Call(uintptr(hwnd), uintptr(id))
}
