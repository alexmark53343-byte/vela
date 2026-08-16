// Package logx writes Vela's structured local log.
//
// The specification is explicit about what must never reach disk: file
// contents, and personal data generally. So this logger records the shape of
// what happened (intent, tools, guardrail verdict, verifier verdict, errors)
// and redacts the values that would identify the user.
package logx

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Level is a log severity.
type Level string

const (
	Debug Level = "debug"
	Info  Level = "info"
	Warn  Level = "warn"
	Error Level = "error"
)

// Entry is one structured record.
type Entry struct {
	Time    time.Time      `json:"time"`
	Level   Level          `json:"level"`
	Event   string         `json:"event"`
	Op      string         `json:"op,omitempty"`
	Message string         `json:"message,omitempty"`
	Fields  map[string]any `json:"fields,omitempty"`
}

// Logger appends JSON lines to a per-day file.
type Logger struct {
	mu     sync.Mutex
	w      io.WriteCloser
	dir    string
	day    string
	minLvl Level
}

var levelRank = map[Level]int{Debug: 0, Info: 1, Warn: 2, Error: 3}

// New opens (or creates) today's log file in dir.
func New(dir string, min Level) (*Logger, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	l := &Logger{dir: dir, minLvl: min}
	if err := l.rotate(); err != nil {
		return nil, err
	}
	return l, nil
}

// NewDiscard returns a logger that drops everything, for tests.
func NewDiscard() *Logger { return &Logger{w: nopCloser{io.Discard}, minLvl: Error} }

type nopCloser struct{ io.Writer }

func (nopCloser) Close() error { return nil }

func (l *Logger) rotate() error {
	day := time.Now().Format("2006-01-02")
	if l.w != nil && day == l.day {
		return nil
	}
	if l.w != nil {
		l.w.Close()
	}
	f, err := os.OpenFile(filepath.Join(l.dir, "vela-"+day+".log"),
		os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	l.w, l.day = f, day
	return nil
}

// Close flushes and closes the underlying file.
func (l *Logger) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.w == nil {
		return nil
	}
	err := l.w.Close()
	l.w = nil
	return err
}

func (l *Logger) log(level Level, event string, fields map[string]any, msg string) {
	if l == nil {
		return
	}
	if levelRank[level] < levelRank[l.minLvl] {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.w == nil {
		return
	}
	if l.dir != "" {
		_ = l.rotate()
	}
	e := Entry{
		Time:    time.Now(),
		Level:   level,
		Event:   event,
		Message: Redact(msg),
		Fields:  RedactFields(fields),
	}
	b, err := json.Marshal(e)
	if err != nil {
		return
	}
	l.w.Write(append(b, '\n'))
}

func (l *Logger) Debug(event string, fields map[string]any) { l.log(Debug, event, fields, "") }
func (l *Logger) Info(event string, fields map[string]any)  { l.log(Info, event, fields, "") }
func (l *Logger) Warn(event string, fields map[string]any)  { l.log(Warn, event, fields, "") }

// Error records a failure. The error text is redacted like everything else,
// because Windows error strings routinely embed full paths.
func (l *Logger) Error(event string, err error, fields map[string]any) {
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	l.log(Error, event, fields, msg)
}

var (
	userProfileRe = regexp.MustCompile(`(?i)([A-Za-z]:\\Users\\)[^\\/:*?"<>|\r\n]+`)
	homeSlashRe   = regexp.MustCompile(`(?i)(/Users/|/home/)[^/\r\n]+`)
)

// Redact strips personally identifying fragments from free text. It keeps the
// structure of a path so logs stay diagnosable, and removes the identity.
func Redact(s string) string {
	if s == "" {
		return s
	}
	s = userProfileRe.ReplaceAllString(s, "${1}<user>")
	s = homeSlashRe.ReplaceAllString(s, "${1}<user>")
	if u := os.Getenv("USERNAME"); len(u) > 2 {
		s = strings.ReplaceAll(s, u, "<user>")
	}
	return s
}

// sensitiveKey matches field names whose values must never be written out,
// regardless of content.
func sensitiveKey(k string) bool {
	k = strings.ToLower(k)
	for _, bad := range []string{"password", "secret", "token", "apikey", "api_key",
		"credential", "cookie", "content", "body", "prompt_text"} {
		if strings.Contains(k, bad) {
			return true
		}
	}
	return false
}

// RedactFields sanitises a field map: sensitive keys are dropped entirely,
// string values are redacted, and nested maps are handled recursively.
func RedactFields(in map[string]any) map[string]any {
	if in == nil {
		return nil
	}
	out := make(map[string]any, len(in))
	for k, v := range in {
		if sensitiveKey(k) {
			out[k] = "<redacted>"
			continue
		}
		switch t := v.(type) {
		case string:
			out[k] = Redact(t)
		case error:
			out[k] = Redact(t.Error())
		case map[string]any:
			out[k] = RedactFields(t)
		case []string:
			cp := make([]string, len(t))
			for i, s := range t {
				cp[i] = Redact(s)
			}
			out[k] = cp
		default:
			out[k] = v
		}
	}
	return out
}

// F is shorthand for building field maps at call sites.
func F(kv ...any) map[string]any {
	m := make(map[string]any, len(kv)/2)
	for i := 0; i+1 < len(kv); i += 2 {
		k, ok := kv[i].(string)
		if !ok {
			k = fmt.Sprint(kv[i])
		}
		m[k] = kv[i+1]
	}
	return m
}
