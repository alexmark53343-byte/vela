package logx

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRedactStripsTheWindowsUserFolder(t *testing.T) {
	cases := map[string]string{
		`C:\Users\alexm\AppData\Roaming\.minecraft`: `C:\Users\<user>\AppData\Roaming\.minecraft`,
		`open D:\Users\Bob\Desktop\clip.mp4 failed`: `open D:\Users\<user>\Desktop\clip.mp4 failed`,
		`/Users/someone/Movies/a.mov`:               `/Users/<user>/Movies/a.mov`,
		`nothing personal here`:                     `nothing personal here`,
	}
	for in, want := range cases {
		if got := Redact(in); got != want {
			t.Errorf("Redact(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRedactRemovesTheAccountName(t *testing.T) {
	t.Setenv("USERNAME", "alexmark")
	got := Redact("process owner is alexmark")
	if strings.Contains(got, "alexmark") {
		t.Errorf("the account name survived redaction: %q", got)
	}
}

func TestSensitiveFieldsNeverReachDisk(t *testing.T) {
	fields := RedactFields(map[string]any{
		"password":     "hunter2",
		"api_key":      "sk-live-abcdef",
		"cookie":       "session=1",
		"file_content": "the whole document",
		"prompt_text":  "what the user typed",
		"count":        7,
	})
	for _, key := range []string{"password", "api_key", "cookie", "file_content", "prompt_text"} {
		if fields[key] != "<redacted>" {
			t.Errorf("field %q was written through as %v", key, fields[key])
		}
	}
	if fields["count"] != 7 {
		t.Error("harmless fields should pass through unchanged")
	}
}

func TestNestedFieldsAreRedactedToo(t *testing.T) {
	out := RedactFields(map[string]any{
		"outer": map[string]any{"token": "abc", "path": `C:\Users\alexm\x`},
		"paths": []string{`C:\Users\alexm\a`, `C:\Users\alexm\b`},
	})
	inner := out["outer"].(map[string]any)
	if inner["token"] != "<redacted>" {
		t.Error("a nested secret was not redacted")
	}
	if !strings.Contains(inner["path"].(string), "<user>") {
		t.Error("a nested path was not redacted")
	}
	for _, p := range out["paths"].([]string) {
		if !strings.Contains(p, "<user>") {
			t.Errorf("path slice entry %q was not redacted", p)
		}
	}
}

func TestLogWritesOneJSONObjectPerLine(t *testing.T) {
	dir := t.TempDir()
	l, err := New(dir, Debug)
	if err != nil {
		t.Fatal(err)
	}
	l.Info("hardware.detected", F("cores", 8))
	l.Warn("hotkey.unavailable", F("hotkey", "Ctrl+Space"))
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}

	matches, _ := filepath.Glob(filepath.Join(dir, "vela-*.log"))
	if len(matches) != 1 {
		t.Fatalf("expected one log file, found %d", len(matches))
	}
	f, err := os.Open(matches[0])
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	lines := 0
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		var e Entry
		if err := json.Unmarshal(scanner.Bytes(), &e); err != nil {
			t.Fatalf("line %d is not valid JSON: %v", lines+1, err)
		}
		if e.Event == "" {
			t.Error("an entry was written without an event name")
		}
		lines++
	}
	if lines != 2 {
		t.Fatalf("wrote %d lines, want 2", lines)
	}
}

func TestErrorTextIsRedactedBeforeItIsRecorded(t *testing.T) {
	dir := t.TempDir()
	l, err := New(dir, Debug)
	if err != nil {
		t.Fatal(err)
	}
	l.Error("file.open_failed", os.ErrPermission, F("path", `C:\Users\alexm\secret\notes.txt`))
	l.Close()

	matches, _ := filepath.Glob(filepath.Join(dir, "vela-*.log"))
	data, err := os.ReadFile(matches[0])
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), `Users\alexm`) {
		t.Errorf("the user folder reached the log file: %s", data)
	}
}

func TestLevelFilteringDropsQuietEntries(t *testing.T) {
	dir := t.TempDir()
	l, err := New(dir, Warn)
	if err != nil {
		t.Fatal(err)
	}
	l.Debug("noise", nil)
	l.Info("also noise", nil)
	l.Warn("kept", nil)
	l.Close()

	matches, _ := filepath.Glob(filepath.Join(dir, "vela-*.log"))
	data, _ := os.ReadFile(matches[0])
	if strings.Contains(string(data), "noise") {
		t.Error("entries below the minimum level were written")
	}
	if !strings.Contains(string(data), "kept") {
		t.Error("an entry at the minimum level was dropped")
	}
}

func TestNilLoggerIsSafe(t *testing.T) {
	var l *Logger
	l.Info("no panic please", nil) // must not panic
}
