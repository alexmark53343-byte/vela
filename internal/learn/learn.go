// Package learn is Vela's memory of its own mistakes.
//
// The weights cannot be retrained here: there is no C toolchain on this
// machine, no training data worth the name, and a user who was promised one
// download is not going to be asked for a second. What can be improved is
// everything around the weights. A model that answered UNKNOWN to "apri curse"
// yesterday should not answer UNKNOWN to it today, and the fix is not a better
// model, it is remembering what happened.
//
// Three things are remembered, and nothing else:
//
//   - examples: a request and the intent it turned out to be, fed back into the
//     prompt so the model sees how this person phrases things
//   - aliases: the spoken name of an application and what it actually resolved
//     to, so "curse" reaches CurseForge without searching the Start Menu again
//   - places: directories that produced results, so searches start where this
//     person's files actually live
//
// Two rules keep this honest. Nothing is learned from a plan the user refused:
// saying no is a correction, not an example to repeat. And nothing is written
// at all when the user has turned history off, because a preference that only
// covers some of the record is not a preference.
package learn

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Version is the on-disk format. A file from the future is left alone rather
// than rewritten into something older Vela can read.
const Version = 1

// Limits keep the store from growing without bound and the prompt from growing
// with it.
const (
	maxExamples = 200
	maxAliases  = 200
	maxPlaces   = 100

	// PromptExamples is how many learned examples reach the model at once.
	// More is not better: the system prompt is already the largest fixed cost
	// of every request, and a long one measurably slowed classification down.
	PromptExamples = 4
	// PromptBudget caps the injected block, in characters.
	PromptBudget = 600
)

// Example is a request and what it turned out to mean.
type Example struct {
	Request string    `json:"request"`
	Kind    string    `json:"kind"`
	At      time.Time `json:"at"`
	// Uses counts how often this example has been sent to the model, which is
	// how a genuinely typical phrasing outlives a one-off.
	Uses int `json:"uses"`
}

// Alias records that a spoken name resolved to a real application.
type Alias struct {
	Resolved string    `json:"resolved"`
	Path     string    `json:"path"`
	At       time.Time `json:"at"`
}

type data struct {
	Version  int              `json:"version"`
	Examples []Example        `json:"examples,omitempty"`
	Aliases  map[string]Alias `json:"aliases,omitempty"`
	Places   map[string]int   `json:"places,omitempty"`
}

// Store is the on-disk memory. The zero value is not usable; call Open.
type Store struct {
	path string
	// enabled is false when the user has turned history off. The store still
	// works in memory for the current run so behaviour does not change
	// mid-session; it simply never reaches the disk.
	enabled bool

	mu    sync.Mutex
	d     data
	dirty bool
}

// Open reads the store, or starts an empty one.
//
// A corrupt or unreadable file is not an error worth stopping for: the correct
// behaviour is the behaviour Vela had before it ever learned anything.
func Open(path string, enabled bool) *Store {
	s := &Store{path: path, enabled: enabled}
	s.d = data{Version: Version, Aliases: map[string]Alias{}, Places: map[string]int{}}

	raw, err := os.ReadFile(path)
	if err != nil {
		return s
	}
	var loaded data
	if err := json.Unmarshal(raw, &loaded); err != nil {
		return s
	}
	if loaded.Version > Version {
		// Written by a newer Vela. Read nothing and, more importantly, write
		// nothing over it.
		s.enabled = false
		return s
	}
	if loaded.Aliases == nil {
		loaded.Aliases = map[string]Alias{}
	}
	if loaded.Places == nil {
		loaded.Places = map[string]int{}
	}
	loaded.Version = Version
	s.d = loaded
	return s
}

// LearnExample records that a request meant a particular intent.
//
// Refused plans must never arrive here. The caller decides that, because only
// the caller knows whether the user agreed.
func (s *Store) LearnExample(request, kind string) {
	request = strings.TrimSpace(request)
	if request == "" || kind == "" || kind == "UNKNOWN" {
		// UNKNOWN is not a lesson. Teaching the model to answer "I don't know"
		// more confidently is the opposite of the point.
		return
	}
	if len(request) > 120 {
		return // a paragraph is not a phrasing worth generalising from
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	key := normalise(request)
	for i := range s.d.Examples {
		if normalise(s.d.Examples[i].Request) == key {
			s.d.Examples[i].Kind = kind
			s.d.Examples[i].At = time.Now()
			s.dirty = true
			return
		}
	}
	s.d.Examples = append(s.d.Examples, Example{Request: request, Kind: kind, At: time.Now()})
	s.dirty = true
	s.evictExamples()
}

// evictExamples drops the least useful when the store is full: rarely sent and
// long unused. Callers hold the lock.
func (s *Store) evictExamples() {
	if len(s.d.Examples) <= maxExamples {
		return
	}
	sort.SliceStable(s.d.Examples, func(i, j int) bool {
		a, b := s.d.Examples[i], s.d.Examples[j]
		if a.Uses != b.Uses {
			return a.Uses > b.Uses
		}
		return a.At.After(b.At)
	})
	s.d.Examples = s.d.Examples[:maxExamples]
}

// LearnAlias records that a spoken application name resolved to a real one.
func (s *Store) LearnAlias(spoken, resolved, path string) {
	spoken, resolved = strings.TrimSpace(spoken), strings.TrimSpace(resolved)
	if spoken == "" || resolved == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.d.Aliases) >= maxAliases {
		s.evictOldestAlias()
	}
	s.d.Aliases[normalise(spoken)] = Alias{Resolved: resolved, Path: path, At: time.Now()}
	s.dirty = true
}

func (s *Store) evictOldestAlias() {
	var oldestKey string
	var oldest time.Time
	for k, v := range s.d.Aliases {
		if oldestKey == "" || v.At.Before(oldest) {
			oldestKey, oldest = k, v.At
		}
	}
	delete(s.d.Aliases, oldestKey)
}

// Alias returns what a spoken name resolved to last time.
func (s *Store) Alias(spoken string) (Alias, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.d.Aliases[normalise(spoken)]
	return a, ok
}

// LearnPlace records a directory that produced results.
func (s *Store) LearnPlace(dir string) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.d.Places) >= maxPlaces {
		s.evictLeastUsedPlace()
	}
	s.d.Places[filepath.Clean(dir)]++
	s.dirty = true
}

func (s *Store) evictLeastUsedPlace() {
	var worstKey string
	worst := 1 << 30
	for k, v := range s.d.Places {
		if worstKey == "" || v < worst {
			worstKey, worst = k, v
		}
	}
	delete(s.d.Places, worstKey)
}

// Places lists the directories that have produced results, best first.
func (s *Store) Places(max int) []string {
	s.mu.Lock()
	defer s.mu.Unlock()

	type kv struct {
		dir string
		n   int
	}
	all := make([]kv, 0, len(s.d.Places))
	for d, n := range s.d.Places {
		all = append(all, kv{d, n})
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].n != all[j].n {
			return all[i].n > all[j].n
		}
		return all[i].dir < all[j].dir
	})
	out := make([]string, 0, max)
	for i, e := range all {
		if i >= max {
			break
		}
		out = append(out, e.dir)
	}
	return out
}

// Relevant returns the learned examples closest to a new request.
//
// Closeness is word overlap, not embeddings. That is a deliberate choice: an
// embedding model is a second download, a second load and a second thing to go
// wrong, to rank four short strings.
func (s *Store) Relevant(request string, max int) []Example {
	s.mu.Lock()
	defer s.mu.Unlock()

	want := words(request)
	if len(want) == 0 || len(s.d.Examples) == 0 {
		return nil
	}

	type scored struct {
		ex Example
		i  int
		s  float64
	}
	var ranked []scored
	for i, ex := range s.d.Examples {
		overlap := 0
		have := words(ex.Request)
		for w := range have {
			if want[w] {
				overlap++
			}
		}
		if overlap == 0 {
			continue
		}
		// Normalise by length so a long stored request does not win on volume.
		score := float64(overlap) / float64(len(have)+len(want)-overlap)
		ranked = append(ranked, scored{ex, i, score})
	}
	sort.SliceStable(ranked, func(i, j int) bool { return ranked[i].s > ranked[j].s })

	out := make([]Example, 0, max)
	for i, r := range ranked {
		if i >= max {
			break
		}
		s.d.Examples[r.i].Uses++
		s.dirty = true
		out = append(out, r.ex)
	}
	return out
}

// Prompt renders the block that is appended to the system prompt.
//
// It returns an empty string when there is nothing useful to say, which is the
// common case early on and must cost the model nothing.
func (s *Store) Prompt(request string) string {
	examples := s.Relevant(request, PromptExamples)
	if len(examples) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("This user's past requests and what they meant:\n")
	for _, ex := range examples {
		line := "- \"" + ex.Request + "\" -> " + ex.Kind + "\n"
		if b.Len()+len(line) > PromptBudget {
			break
		}
		b.WriteString(line)
	}
	if strings.Count(b.String(), "\n") < 2 {
		return ""
	}
	return strings.TrimRight(b.String(), "\n")
}

// Save writes the store if anything changed and the user allows it.
func (s *Store) Save() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.enabled || !s.dirty || s.path == "" {
		return nil
	}
	raw, err := json.MarshalIndent(s.d, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	// Written beside and renamed, so an interrupted save cannot leave a
	// half-written file that the next run refuses to read.
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.path); err != nil {
		os.Remove(tmp)
		return err
	}
	s.dirty = false
	return nil
}

// Forget empties the store, on disk as well as in memory.
func (s *Store) Forget() error {
	s.mu.Lock()
	s.d = data{Version: Version, Aliases: map[string]Alias{}, Places: map[string]int{}}
	s.dirty = false
	path := s.path
	s.mu.Unlock()

	if path == "" {
		return nil
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// Counts reports what has been learned, for the diagnostics screen.
func (s *Store) Counts() (examples, aliases, places int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.d.Examples), len(s.d.Aliases), len(s.d.Places)
}

// normalise reduces a string for comparison: case and punctuation are not part
// of what someone meant.
func normalise(s string) string {
	var b strings.Builder
	lastSpace := true
	for _, r := range strings.ToLower(s) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r > 127:
			b.WriteRune(r)
			lastSpace = false
		default:
			if !lastSpace {
				b.WriteByte(' ')
				lastSpace = true
			}
		}
	}
	return strings.TrimSpace(b.String())
}

// words splits a request into a set, ignoring the very short ones that carry no
// signal in any of the languages Vela speaks.
func words(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(normalise(s)) {
		if len([]rune(w)) < 3 {
			continue
		}
		out[w] = true
	}
	return out
}
