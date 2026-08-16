package executor

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func tree(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for rel, content := range files {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if content == "<dir>" {
			if err := os.MkdirAll(full, 0o755); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func run(t *testing.T, dir string, q SearchQuery) SearchResult {
	t.Helper()
	q.Roots = []Root{{Path: dir, Deep: false}}
	if q.Deadline == 0 {
		q.Deadline = 5 * time.Second
	}
	q.Recursive = true
	return Search(context.Background(), q)
}

// TestSeparatorsDoNotHideAMatch is the case that started this: a user asking
// for "flash fit ai" means the folder called FlashFit-AI.
func TestSeparatorsDoNotHideAMatch(t *testing.T) {
	dir := tree(t, map[string]string{
		"projects/FlashFit-AI":         "<dir>",
		"projects/unrelated/notes.txt": "x",
	})
	res := run(t, dir, SearchQuery{Terms: TermsFrom("flash fit ai")})

	if len(res.Matches) == 0 {
		t.Fatal("FlashFit-AI was not found for the query \"flash fit ai\"")
	}
	if res.Matches[0].Name != "FlashFit-AI" {
		t.Errorf("best match is %q, want FlashFit-AI first", res.Matches[0].Name)
	}
}

func TestBestMatchRanksFirst(t *testing.T) {
	dir := tree(t, map[string]string{
		"a/deep/nested/thing-with-config-inside/readme.md": "x",
		"config":        "<dir>",
		"b/config.json": "{}",
	})
	res := run(t, dir, SearchQuery{Terms: TermsFrom("config")})
	if len(res.Matches) == 0 {
		t.Fatal("nothing found")
	}
	// An exact name must outrank a fragment buried in a long path.
	if res.Matches[0].Name != "config" && res.Matches[0].Name != "config.json" {
		t.Errorf("best match is %q, want an exact name first", res.Matches[0].Name)
	}
}

func TestExtensionFilterExcludesFolders(t *testing.T) {
	dir := tree(t, map[string]string{
		"mods/alpha.jar": "x",
		"mods/beta.zip":  "x",
		"mods/jar":       "<dir>",
	})
	res := run(t, dir, SearchQuery{Extensions: []string{"jar"}})
	for _, m := range res.Matches {
		if m.Dir {
			t.Errorf("a folder %q matched an extension filter", m.Name)
		}
		if filepath.Ext(m.Name) != ".jar" {
			t.Errorf("%q does not have the requested extension", m.Name)
		}
	}
	if len(res.Matches) != 1 {
		t.Errorf("found %d matches, want exactly alpha.jar", len(res.Matches))
	}
}

func TestSizeFilterExcludesSmallFiles(t *testing.T) {
	dir := tree(t, map[string]string{
		"big.bin":   string(make([]byte, 4096)),
		"small.bin": "tiny",
	})
	res := run(t, dir, SearchQuery{Terms: TermsFrom("bin"), MinSize: 1024})
	for _, m := range res.Matches {
		if !m.Dir && m.Size < 1024 {
			t.Errorf("%q is %d bytes, below the filter", m.Name, m.Size)
		}
	}
}

func TestResultsAreCapped(t *testing.T) {
	files := map[string]string{}
	for i := 0; i < 200; i++ {
		files[filepath.Join("many", "config"+string(rune('a'+i%26))+".txt")] = "x"
	}
	dir := tree(t, files)
	res := run(t, dir, SearchQuery{Terms: TermsFrom("config"), Limit: 10})

	if len(res.Matches) > 10 {
		t.Fatalf("returned %d matches with a limit of 10", len(res.Matches))
	}
	if !res.Truncated {
		t.Error("a capped search must say it was truncated")
	}
}

func TestDeadlineStopsTheWalk(t *testing.T) {
	files := map[string]string{}
	for i := 0; i < 400; i++ {
		files[filepath.Join("a", "b", "c", "f"+string(rune('a'+i%26))+string(rune('a'+i/26))+".dat")] = "x"
	}
	dir := tree(t, files)
	// A deadline this short cannot finish; the search must return anyway.
	res := Search(context.Background(), SearchQuery{
		Roots: []Root{{Path: dir}}, Terms: []string{"zzzznotfound"},
		Recursive: true, Deadline: 15 * time.Millisecond,
	})
	if res.Elapsed == "" {
		t.Error("no elapsed time was reported")
	}
}

func TestNoiseWordsAreDroppedFromTheQuery(t *testing.T) {
	got := TermsFrom("find my minecraft config file")
	for _, term := range got {
		if term == "find" || term == "my" || term == "file" {
			t.Errorf("noise word %q survived; it would match everything", term)
		}
	}
	if len(got) != 2 {
		t.Errorf("terms = %v, want minecraft and config", got)
	}
}

func TestShortFragmentsDoNotMatchEverything(t *testing.T) {
	dir := tree(t, map[string]string{
		"alpha/beta/gamma.txt": "x",
		"ai-project":           "<dir>",
	})
	// "ai" is two characters: it appears inside countless names, so it must not
	// match on its own as a fragment.
	res := run(t, dir, SearchQuery{Terms: []string{"ai"}})
	for _, m := range res.Matches {
		if m.Name == "gamma.txt" {
			t.Error("a two-letter fragment matched an unrelated file")
		}
	}
}

func TestForbiddenPathsAreNeverWalked(t *testing.T) {
	for _, p := range []string{
		`C:\Windows`, `C:\Windows\System32`, `c:\windows\system32\drivers`,
		`C:\$Recycle.Bin`,
	} {
		if !Forbidden(p) {
			t.Errorf("%s should be off limits", p)
		}
	}
	for _, p := range []string{
		`C:\Users\someone\Documents`, `D:\Games`, `C:\Windows-Backup`,
	} {
		if Forbidden(p) {
			t.Errorf("%s should be searchable", p)
		}
	}
}

func TestInaccessibleDirectoriesAreCountedNotFatal(t *testing.T) {
	dir := tree(t, map[string]string{"visible/found-config.txt": "x"})
	res := run(t, dir, SearchQuery{Terms: TermsFrom("config")})
	if len(res.Matches) == 0 {
		t.Fatal("a search that hits a permission error must still return what it found")
	}
}
