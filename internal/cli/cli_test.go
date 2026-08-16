package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/alexm/vela/internal/executor"
)

// TestRunRejectsNonsense checks the argument parsing without touching a model.
//
// These are the paths a user hits by typing the command wrong, which is most
// first attempts, and none of them should start an inference server to find
// out that the request was empty.
func TestRunRejectsNonsense(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want int
	}{
		{"nothing at all", nil, 2},
		{"unknown command", []string{"dance"}, 2},
		{"ask with no request", []string{"ask"}, 2},
		{"ask with only flags", []string{"ask", "-y"}, 2},
		{"unknown flag", []string{"ask", "--turbo", "hello"}, 2},
		{"help", []string{"help"}, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var out, errb bytes.Buffer
			got := Run(context.Background(), c.args,
				Options{Out: &out, Err: &errb, In: strings.NewReader("")})
			if got != c.want {
				t.Errorf("exit %d, want %d (stderr: %s)", got, c.want, errb.String())
			}
		})
	}
}

// TestConfirmDefaultsToNo is the safety property of the whole terminal mode:
// an unattended or unclear answer must never be read as agreement.
func TestConfirmDefaultsToNo(t *testing.T) {
	cases := map[string]bool{
		"y\n": true, "yes\n": true, "s\n": true, "si\n": true, "sì\n": true,
		"Y\n": true, "  yes  \n": true,
		"n\n": false, "no\n": false, "\n": false, "": false,
		"maybe\n": false, "yolo\n": false, "yesterday\n": false,
	}
	for answer, want := range cases {
		s := &session{opts: Options{Err: &bytes.Buffer{}, In: strings.NewReader(answer)}}
		if got := s.confirm("do the thing"); got != want {
			t.Errorf("%q -> %v, want %v", answer, got, want)
		}
	}
}

// TestConfirmSkippedWithYes covers the scripted path, which must not block
// waiting on a terminal that isn't there.
func TestConfirmSkippedWithYes(t *testing.T) {
	s := &session{opts: Options{Yes: true, Err: &bytes.Buffer{}, In: strings.NewReader("")}}
	if !s.confirm("do the thing") {
		t.Fatal("-y did not answer the confirmation")
	}
}

// TestUnverifiedResultSaysSo guards the promise that nothing is reported as
// done unless it was checked afterwards.
func TestUnverifiedResultSaysSo(t *testing.T) {
	var buf bytes.Buffer
	writeResult(&buf, executor.Result{Title: "Created note.txt", Verified: false})
	if !strings.Contains(buf.String(), "not confirmed") {
		t.Errorf("an unverified result was printed as if it had succeeded:\n%s", buf.String())
	}

	buf.Reset()
	writeResult(&buf, executor.Result{Title: "Created note.txt", Verified: true})
	if strings.Contains(buf.String(), "not confirmed") {
		t.Errorf("a verified result was hedged:\n%s", buf.String())
	}
}

// TestFailureIsNotDressedUp checks that a failed run says so first, rather than
// printing a title that reads like success.
func TestFailureIsNotDressedUp(t *testing.T) {
	var buf bytes.Buffer
	writeResult(&buf, executor.Result{
		Title:   "Opened CurseForge",
		Failed:  "CurseForge is not installed on this PC",
		Matches: []executor.Match{{Name: "curse.txt", Path: `C:\tmp\curse.txt`}},
	})
	got := buf.String()
	if !strings.HasPrefix(got, "Couldn't complete") {
		t.Errorf("failure was not the first thing said:\n%s", got)
	}
	if strings.Contains(got, "curse.txt") {
		t.Errorf("results were printed for a run that failed:\n%s", got)
	}
}

// TestLongMatchListIsTruncated keeps a thousand search hits from scrolling the
// answer off the screen.
func TestLongMatchListIsTruncated(t *testing.T) {
	var r executor.Result
	r.Title = "Found"
	r.Verified = true
	for i := 0; i < 50; i++ {
		r.Matches = append(r.Matches, executor.Match{Name: "f", Path: "/tmp/f"})
	}
	var buf bytes.Buffer
	writeResult(&buf, r)
	if !strings.Contains(buf.String(), "and 38 more") {
		t.Errorf("long result list was not truncated:\n%s", buf.String())
	}
}
