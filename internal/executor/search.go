package executor

import (
	"context"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Match is one file or folder the search found.
type Match struct {
	Name     string    `json:"name"`
	Path     string    `json:"path"`
	Dir      bool      `json:"dir"`
	Size     int64     `json:"size"`
	Modified time.Time `json:"modified"`
	// Score ranks how well the entry matched, so the best answer is first
	// rather than merely the first one encountered.
	Score int `json:"-"`
}

// SearchResult is what a search returns.
type SearchResult struct {
	Matches []Match `json:"matches"`
	// Scanned is how many entries were looked at.
	Scanned int `json:"scanned"`
	// Skipped counts directories Windows refused. A search that quietly
	// ignores access errors reports "not found" for something that is there.
	Skipped int `json:"skipped"`
	// Truncated means the limit was reached before the search finished.
	Truncated bool `json:"truncated"`
	// TimedOut means the deadline arrived first.
	TimedOut bool   `json:"timed_out"`
	Elapsed  string `json:"elapsed"`
}

// SearchQuery is a validated search, resolved to real roots.
type SearchQuery struct {
	Roots      []Root
	Terms      []string
	Extensions []string
	MinSize    int64
	WithinDays int
	Recursive  bool
	// Limit caps how many matches are collected.
	Limit int
	// MaxDepth bounds recursion into large roots.
	MaxDepth int
	// Deadline stops the walk even when nothing has been found.
	Deadline time.Duration
}

// Defaults for a search, chosen so a request never becomes a machine-wide scan.
const (
	DefaultLimit    = 60
	DefaultMaxDepth = 6
	DefaultDeadline = 20 * time.Second
)

// skipDirs are directories never worth walking for a user's own files. They are
// deep, enormous, and full of names that match everything.
var skipDirs = map[string]bool{
	"node_modules": true, ".git": true, "$recycle.bin": true,
	"system volume information": true, "windows": true,
	"winsxs": true, "assembly": true, "installer": true,
	"packages": true, "servicing": true, "driverstore": true,
}

// Search walks the resolved roots looking for matches.
//
// It is deliberately breadth-limited rather than exhaustive. The specification
// is explicit that a request must not blindly scan the whole disk, and a search
// that takes four minutes has failed even if it eventually finds the file.
func Search(ctx context.Context, q SearchQuery) SearchResult {
	if q.Limit <= 0 {
		q.Limit = DefaultLimit
	}
	if q.MaxDepth <= 0 {
		q.MaxDepth = DefaultMaxDepth
	}
	if q.Deadline <= 0 {
		q.Deadline = DefaultDeadline
	}

	ctx, cancel := context.WithTimeout(ctx, q.Deadline)
	defer cancel()

	started := time.Now()
	var res SearchResult
	var cutoff time.Time
	if q.WithinDays > 0 {
		cutoff = time.Now().AddDate(0, 0, -q.WithinDays)
	}

	terms := make([]string, 0, len(q.Terms))
	for _, t := range q.Terms {
		if t = strings.ToLower(strings.TrimSpace(t)); t != "" {
			terms = append(terms, t)
		}
	}
	exts := make(map[string]bool, len(q.Extensions))
	for _, e := range q.Extensions {
		exts["."+strings.ToLower(strings.TrimPrefix(e, "."))] = true
	}

	for _, root := range q.Roots {
		if ctx.Err() != nil {
			break
		}
		maxDepth := q.MaxDepth
		switch {
		case root.Everywhere:
			// The user asked for the whole computer. Honour it: the deadline is
			// what keeps this bounded, not an arbitrary depth.
			maxDepth = 64
		case !root.Deep:
			// A shallow root is small enough to walk properly.
			maxDepth = q.MaxDepth + 4
		}
		walkRoot(ctx, root, maxDepth, terms, exts, q, cutoff, &res)
		if len(res.Matches) >= q.Limit {
			res.Truncated = true
			break
		}
	}

	if ctx.Err() != nil && len(res.Matches) < q.Limit {
		res.TimedOut = true
	}

	// Best match first: an exact name beats a fragment buried in a long path.
	sort.SliceStable(res.Matches, func(i, j int) bool {
		if res.Matches[i].Score != res.Matches[j].Score {
			return res.Matches[i].Score > res.Matches[j].Score
		}
		return res.Matches[i].Modified.After(res.Matches[j].Modified)
	})
	if len(res.Matches) > q.Limit {
		res.Matches = res.Matches[:q.Limit]
		res.Truncated = true
	}
	res.Elapsed = time.Since(started).Round(time.Millisecond).String()
	return res
}

func walkRoot(ctx context.Context, root Root, maxDepth int, terms []string,
	exts map[string]bool, q SearchQuery, cutoff time.Time, res *SearchResult) {

	rootDepth := strings.Count(filepath.Clean(root.Path), string(filepath.Separator))

	filepath.WalkDir(root.Path, func(path string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return filepath.SkipAll
		}
		if err != nil {
			// Windows refuses plenty of directories even to their owner. That is
			// normal, not a failure: count it and carry on.
			res.Skipped++
			if d != nil && d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		if d.IsDir() {
			name := strings.ToLower(d.Name())
			if skipDirs[name] || strings.HasPrefix(name, "$") || Unsearchable(path) {
				return filepath.SkipDir
			}
			if q.Recursive || path == root.Path {
				depth := strings.Count(filepath.Clean(path), string(filepath.Separator)) - rootDepth
				if depth >= maxDepth {
					return filepath.SkipDir
				}
			} else if path != root.Path {
				return filepath.SkipDir
			}
		}

		res.Scanned++
		if len(res.Matches) >= q.Limit {
			return filepath.SkipAll
		}

		score, ok := scoreEntry(d, path, terms, exts)
		if !ok {
			return nil
		}

		info, err := d.Info()
		if err != nil {
			res.Skipped++
			return nil
		}
		if q.MinSize > 0 && !d.IsDir() && info.Size() < q.MinSize {
			return nil
		}
		if !cutoff.IsZero() && info.ModTime().Before(cutoff) {
			return nil
		}

		res.Matches = append(res.Matches, Match{
			Name: d.Name(), Path: path, Dir: d.IsDir(),
			Size: info.Size(), Modified: info.ModTime(), Score: score,
		})
		return nil
	})
}

// scoreEntry decides whether an entry matches and how well.
//
// Ranking matters more than it looks: a user asking for "flash fit ai" wants
// the folder called FlashFit-AI, not the twentieth file whose path happens to
// contain "ai".
func scoreEntry(d fs.DirEntry, path string, terms []string, exts map[string]bool) (int, bool) {
	name := strings.ToLower(d.Name())

	if len(exts) > 0 {
		if d.IsDir() || !exts[strings.ToLower(filepath.Ext(name))] {
			return 0, false
		}
		if len(terms) == 0 {
			return 1, true
		}
	}

	if len(terms) == 0 {
		return 1, len(exts) > 0
	}

	// Compare against a form with separators removed, so "flash fit ai" matches
	// "FlashFit-AI" and "flashfit_ai" alike.
	flat := strings.NewReplacer("-", "", "_", "", " ", "", ".", "").Replace(name)
	joined := strings.Join(terms, "")

	switch {
	case name == joined || flat == joined:
		return 100, true
	case strings.HasPrefix(flat, joined):
		return 80, true
	case strings.Contains(flat, joined):
		return 60, true
	}

	// Every word present somewhere in the name is still a real match.
	all := true
	for _, t := range terms {
		if !strings.Contains(flat, strings.NewReplacer("-", "", "_", "", " ", "", ".", "").Replace(t)) {
			all = false
			break
		}
	}
	if all {
		return 40, true
	}

	// A single distinctive word is worth reporting; a two-letter fragment is
	// not, or every path on the disk matches.
	for _, t := range terms {
		if len(t) >= 4 && strings.Contains(flat, t) {
			return 20, true
		}
	}
	return 0, false
}

// TermsFrom splits a query into search words, dropping noise that would match
// everything.
func TermsFrom(query string) []string {
	fields := strings.FieldsFunc(strings.ToLower(query), func(r rune) bool {
		return r == ' ' || r == '-' || r == '_' || r == ',' || r == '.'
	})
	stop := map[string]bool{
		"the": true, "my": true, "a": true, "of": true, "in": true, "on": true,
		"for": true, "file": true, "files": true, "folder": true, "find": true,
	}
	var out []string
	for _, f := range fields {
		if len(f) < 2 || stop[f] {
			continue
		}
		out = append(out, f)
	}
	if len(out) == 0 && strings.TrimSpace(query) != "" {
		out = append(out, strings.ToLower(strings.TrimSpace(query)))
	}
	return out
}
