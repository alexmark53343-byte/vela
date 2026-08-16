//go:build windows

package win

import "testing"

func TestParseHotkeyAcceptsTheDefault(t *testing.T) {
	hk, err := ParseHotkey("Ctrl+Space")
	if err != nil {
		t.Fatalf("Ctrl+Space should parse: %v", err)
	}
	if hk.VK != VK_SPACE {
		t.Errorf("VK = %#x, want VK_SPACE", hk.VK)
	}
	if hk.Modifiers&MOD_CONTROL == 0 {
		t.Error("the control modifier was lost")
	}
	// Without MOD_NOREPEAT a held shortcut floods the queue with WM_HOTKEY.
	if hk.Modifiers&MOD_NOREPEAT == 0 {
		t.Error("MOD_NOREPEAT should always be set")
	}
}

func TestParseHotkeyIsOrderAndCaseInsensitive(t *testing.T) {
	a, err := ParseHotkey("Ctrl+Shift+K")
	if err != nil {
		t.Fatal(err)
	}
	b, err := ParseHotkey("shift + CTRL + k")
	if err != nil {
		t.Fatal(err)
	}
	if a.Modifiers != b.Modifiers || a.VK != b.VK {
		t.Errorf("%+v and %+v should be the same shortcut", a, b)
	}
}

func TestParseHotkeyHandlesFunctionAndDigitKeys(t *testing.T) {
	if hk, err := ParseHotkey("Alt+F2"); err != nil || hk.VK != 0x71 {
		t.Errorf("Alt+F2 gave %+v, %v", hk, err)
	}
	if hk, err := ParseHotkey("Win+3"); err != nil || hk.VK != '3' {
		t.Errorf("Win+3 gave %+v, %v", hk, err)
	}
}

func TestParseHotkeyRejectsUnusableShortcuts(t *testing.T) {
	for _, s := range []string{
		"",            // nothing at all
		"Space",       // no modifier: would swallow the space bar system-wide
		"Ctrl",        // modifier with no key
		"Ctrl+Banana", // unknown key
		"Ctrl+Shift+", // trailing separator, no key
	} {
		if _, err := ParseHotkey(s); err == nil {
			t.Errorf("ParseHotkey(%q) was accepted; it must be rejected", s)
		}
	}
}
