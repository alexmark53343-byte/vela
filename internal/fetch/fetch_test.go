package fetch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func digest(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func payload(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i % 251)
	}
	return b
}

// rangeServer serves body and honours Range requests, like a real CDN.
func rangeServer(body []byte, honourRange bool) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := int64(0)
		if rng := r.Header.Get("Range"); rng != "" && honourRange {
			var from int64
			if _, err := fmt.Sscanf(rng, "bytes=%d-", &from); err == nil && from < int64(len(body)) {
				start = from
				w.Header().Set("Content-Range",
					fmt.Sprintf("bytes %d-%d/%d", start, len(body)-1, len(body)))
				w.Header().Set("Content-Length", strconv.Itoa(len(body)-int(start)))
				w.WriteHeader(http.StatusPartialContent)
				w.Write(body[start:])
				return
			}
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		w.WriteHeader(http.StatusOK)
		w.Write(body)
	}))
}

func TestDownloadWritesAndVerifies(t *testing.T) {
	body := payload(64 * 1024)
	srv := rangeServer(body, true)
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "model.gguf")
	var last Progress
	err := Download(context.Background(), Request{
		URL: srv.URL, Dest: dest, SHA256: digest(body), Bytes: int64(len(body)),
		OnProgress: func(p Progress) { last = p },
	}, nil)
	if err != nil {
		t.Fatalf("Download: %v", err)
	}

	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(body) {
		t.Error("the installed file does not match what was served")
	}
	if _, err := os.Stat(dest + ".part"); err == nil {
		t.Error("the partial file was left behind after a successful download")
	}
	if last.Downloaded == 0 {
		t.Error("no progress was ever reported")
	}
}

func TestCorruptedDownloadIsNeverInstalled(t *testing.T) {
	body := payload(32 * 1024)
	srv := rangeServer(body, true)
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "model.gguf")
	err := Download(context.Background(), Request{
		URL: srv.URL, Dest: dest,
		SHA256: digest([]byte("something else entirely")),
		Bytes:  int64(len(body)),
	}, nil)

	if !errors.Is(err, ErrVerification) {
		t.Fatalf("err = %v, want a verification failure", err)
	}
	if _, err := os.Stat(dest); err == nil {
		t.Error("a file that failed verification was installed anyway")
	}
	// Poisoned bytes must not become the resume point for the next attempt.
	if _, err := os.Stat(dest + ".part"); err == nil {
		t.Error("the failed partial file was kept and would be resumed from")
	}
}

func TestTruncatedDownloadIsRejected(t *testing.T) {
	body := payload(10 * 1024)
	srv := rangeServer(body, true)
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "model.gguf")
	err := Download(context.Background(), Request{
		URL: srv.URL, Dest: dest, SHA256: digest(body),
		Bytes: int64(len(body)) + 5000, // server has fewer bytes than promised
	}, nil)
	if err == nil {
		t.Fatal("a short file was accepted")
	}
	if _, statErr := os.Stat(dest); statErr == nil {
		t.Error("a short file was installed")
	}
}

func TestDownloadResumesFromAPartialFile(t *testing.T) {
	body := payload(48 * 1024)
	srv := rangeServer(body, true)
	defer srv.Close()

	dir := t.TempDir()
	dest := filepath.Join(dir, "model.gguf")
	// A previous attempt got a third of the way.
	third := len(body) / 3
	if err := os.WriteFile(dest+".part", body[:third], 0o644); err != nil {
		t.Fatal(err)
	}

	var sawResume bool
	err := Download(context.Background(), Request{
		URL: srv.URL, Dest: dest, SHA256: digest(body), Bytes: int64(len(body)),
		OnProgress: func(p Progress) {
			if p.Resumed {
				sawResume = true
			}
		},
	}, nil)
	if err != nil {
		t.Fatalf("Download: %v", err)
	}
	got, _ := os.ReadFile(dest)
	if string(got) != string(body) {
		t.Fatal("the resumed file does not match the original")
	}
	if !sawResume {
		t.Error("the transfer did not report itself as resumed")
	}
}

func TestResumeStillVerifiesTheWholeFile(t *testing.T) {
	body := payload(24 * 1024)
	srv := rangeServer(body, true)
	defer srv.Close()

	dir := t.TempDir()
	dest := filepath.Join(dir, "model.gguf")
	// The partial file is the right length but the wrong bytes: resuming
	// blindly would append good data onto bad and install a broken model.
	bad := make([]byte, len(body)/2)
	for i := range bad {
		bad[i] = 0xFF
	}
	if err := os.WriteFile(dest+".part", bad, 0o644); err != nil {
		t.Fatal(err)
	}

	err := Download(context.Background(), Request{
		URL: srv.URL, Dest: dest, SHA256: digest(body), Bytes: int64(len(body)),
	}, nil)
	if !errors.Is(err, ErrVerification) {
		t.Fatalf("err = %v; a poisoned resume must fail verification", err)
	}
	if _, statErr := os.Stat(dest); statErr == nil {
		t.Error("a corrupt resumed file was installed")
	}
}

func TestServerIgnoringRangeStartsOver(t *testing.T) {
	body := payload(16 * 1024)
	srv := rangeServer(body, false) // always replies 200 with the whole file
	defer srv.Close()

	dir := t.TempDir()
	dest := filepath.Join(dir, "model.gguf")
	if err := os.WriteFile(dest+".part", body[:1000], 0o644); err != nil {
		t.Fatal(err)
	}

	if err := Download(context.Background(), Request{
		URL: srv.URL, Dest: dest, SHA256: digest(body), Bytes: int64(len(body)),
	}, nil); err != nil {
		t.Fatalf("Download: %v", err)
	}
	got, _ := os.ReadFile(dest)
	if string(got) != string(body) {
		t.Error("restarting after an ignored range produced the wrong file")
	}
}

func TestCancellationKeepsThePartialFileForLater(t *testing.T) {
	body := payload(4 << 20)
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		w.WriteHeader(http.StatusOK)
		for i := 0; i < len(body); i += 8 << 10 {
			end := i + (8 << 10)
			if end > len(body) {
				end = len(body)
			}
			w.Write(body[i:end])
			w.(http.Flusher).Flush()
			time.Sleep(3 * time.Millisecond)
		}
	}))
	defer slow.Close()

	dir := t.TempDir()
	dest := filepath.Join(dir, "model.gguf")
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(60 * time.Millisecond)
		cancel()
	}()

	err := Download(ctx, Request{
		URL: slow.URL, Dest: dest, SHA256: digest(body), Bytes: int64(len(body)),
	}, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if _, statErr := os.Stat(dest); statErr == nil {
		t.Error("a cancelled download was installed")
	}
	// The whole point of resumability: the work so far is kept.
	if info, statErr := os.Stat(dest + ".part"); statErr != nil || info.Size() == 0 {
		t.Error("cancellation discarded the partial file instead of keeping it")
	}
}

func TestAlreadyInstalledFileIsNotDownloadedAgain(t *testing.T) {
	body := payload(8 * 1024)
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.Write(body)
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "model.gguf")
	if err := os.WriteFile(dest, body, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Download(context.Background(), Request{
		URL: srv.URL, Dest: dest, SHA256: digest(body), Bytes: int64(len(body)),
	}, nil); err != nil {
		t.Fatal(err)
	}
	if hits != 0 {
		t.Errorf("the server was contacted %d times for a file already on disk", hits)
	}
}

func TestDownloadRefusedWithoutADigest(t *testing.T) {
	err := Download(context.Background(), Request{
		URL: "http://example.invalid/x", Dest: filepath.Join(t.TempDir(), "x"),
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "digest") {
		t.Fatalf("err = %v; an unverifiable download must be refused outright", err)
	}
}

func TestDiskSpaceIsCheckedBeforeDownloading(t *testing.T) {
	body := payload(1024)
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.Write(body)
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "model.gguf")
	err := Download(context.Background(), Request{
		URL: srv.URL, Dest: dest, SHA256: digest(body), Bytes: 50 << 30,
	}, func(string) (uint64, error) { return 1 << 30, nil })

	if !errors.Is(err, ErrNotEnoughSpace) {
		t.Fatalf("err = %v, want ErrNotEnoughSpace", err)
	}
	if hits != 0 {
		t.Error("the transfer started despite there being no room for it")
	}
}

func TestHTTPErrorIsReportedPlainly(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "gone", http.StatusNotFound)
	}))
	defer srv.Close()

	err := Download(context.Background(), Request{
		URL: srv.URL, Dest: filepath.Join(t.TempDir(), "x"),
		SHA256: digest([]byte("x")), Bytes: 1,
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("err = %v, want the HTTP status surfaced", err)
	}
}

func TestProgressReportsRateAndRemaining(t *testing.T) {
	body := payload(2 << 20)
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		for i := 0; i < len(body); i += 64 << 10 {
			end := i + (64 << 10)
			if end > len(body) {
				end = len(body)
			}
			w.Write(body[i:end])
			w.(http.Flusher).Flush()
			time.Sleep(12 * time.Millisecond)
		}
	}))
	defer slow.Close()

	var withRate int
	err := Download(context.Background(), Request{
		URL: slow.URL, Dest: filepath.Join(t.TempDir(), "m"),
		SHA256: digest(body), Bytes: int64(len(body)),
		OnProgress: func(p Progress) {
			if p.BytesPerSecond > 0 && p.Percent > 0 {
				withRate++
			}
		},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if withRate == 0 {
		t.Error("no progress update carried a transfer rate")
	}
}
