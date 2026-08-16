//go:build windows

package win

import "testing"

func TestRectCoversMonitor(t *testing.T) {
	monitor := RECT{Left: 0, Top: 0, Right: 2560, Bottom: 1440}
	cases := []struct {
		name   string
		window RECT
		want   bool
	}{
		{"exact fullscreen", RECT{0, 0, 2560, 1440}, true},
		{"borderless overshoot", RECT{-1, -1, 2561, 1441}, true},
		{"within tolerance", RECT{1, 1, 2559, 1439}, true},
		{"maximised with taskbar", RECT{0, 0, 2560, 1400}, false},
		{"large window", RECT{100, 100, 2400, 1300}, false},
		{"small window", RECT{600, 400, 1400, 900}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := RectCoversMonitor(c.window, monitor); got != c.want {
				t.Fatalf("RectCoversMonitor(%+v) = %v, want %v", c.window, got, c.want)
			}
		})
	}
}

func TestRectCoversMonitorOnASecondaryDisplay(t *testing.T) {
	// A monitor to the right of the primary has a non-zero origin; the check
	// must be relative, not absolute.
	monitor := RECT{Left: 2560, Top: 0, Right: 4480, Bottom: 1080}
	if !RectCoversMonitor(RECT{2560, 0, 4480, 1080}, monitor) {
		t.Error("a fullscreen window on a secondary monitor was not recognised")
	}
	if RectCoversMonitor(RECT{0, 0, 2560, 1440}, monitor) {
		t.Error("a window on the primary monitor was matched against the secondary")
	}
}
