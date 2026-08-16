// Package fetch downloads large files safely.
//
// "Safely" means four things the specification insists on: the transfer can be
// resumed rather than restarted, it can be cancelled, the result is checked
// against a known digest before it is installed, and a failure never leaves
// something in place that looks finished.
package fetch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Progress describes an in-flight transfer.
type Progress struct {
	Downloaded     int64         `json:"downloaded"`
	Total          int64         `json:"total"`
	Percent        float64       `json:"percent"`
	BytesPerSecond float64       `json:"bytes_per_second"`
	Remaining      time.Duration `json:"-"`
	RemainingSecs  int64         `json:"remaining_seconds"`
	// Resumed marks a transfer that picked up where an earlier one stopped.
	Resumed bool `json:"resumed"`
}

// Request describes what to download and how to check it.
type Request struct {
	URL  string
	Dest string
	// SHA256 is required. A download nobody can verify is not installable.
	SHA256 string
	// Bytes is the expected size, used for the disk-space precheck and to
	// detect a truncated transfer. Zero means unknown.
	Bytes int64
	// OnProgress is called at most a few times a second.
	OnProgress func(Progress)
	// UserAgent identifies Vela to the server.
	UserAgent string
}

// ErrVerification means the bytes arrived but are not the bytes we asked for.
var ErrVerification = errors.New("downloaded file failed verification")

// ErrNotEnoughSpace means the transfer was refused before it began.
var ErrNotEnoughSpace = errors.New("not enough free disk space")

const (
	progressInterval = 200 * time.Millisecond
	// spareSpace is kept free beyond the file itself so the machine does not
	// end the download with a full disk.
	spareSpace = 256 << 20
)

// Download fetches req.URL into req.Dest, resuming a previous attempt when one
// is present.
//
// The file only appears at its final path once it has been verified, so an
// interrupted or corrupted transfer can never be mistaken for a usable one.
func Download(ctx context.Context, req Request, freeSpace func(dir string) (uint64, error)) error {
	if req.SHA256 == "" {
		return errors.New("refusing to download without a digest to verify against")
	}
	if err := os.MkdirAll(filepath.Dir(req.Dest), 0o755); err != nil {
		return fmt.Errorf("prepare destination: %w", err)
	}

	// An already-installed file that verifies is a completed download.
	if ok, _ := verify(req.Dest, req.SHA256); ok {
		report(req, Progress{Downloaded: req.Bytes, Total: req.Bytes, Percent: 100})
		return nil
	}

	part := req.Dest + ".part"
	resumeAt := int64(0)
	if info, err := os.Stat(part); err == nil {
		resumeAt = info.Size()
		// A partial file larger than the expected total is not a resume point,
		// it is garbage from a different file.
		if req.Bytes > 0 && resumeAt >= req.Bytes {
			os.Remove(part)
			resumeAt = 0
		}
	}

	if req.Bytes > 0 && freeSpace != nil {
		if free, err := freeSpace(filepath.Dir(req.Dest)); err == nil {
			if need := uint64(req.Bytes-resumeAt) + spareSpace; free < need {
				return fmt.Errorf("%w: need %.1f GB, have %.1f GB",
					ErrNotEnoughSpace, float64(need)/(1<<30), float64(free)/(1<<30))
			}
		}
	}

	written, err := transfer(ctx, req, part, resumeAt)
	if err != nil {
		return err
	}

	if req.Bytes > 0 && written != req.Bytes {
		os.Remove(part)
		return fmt.Errorf("%w: got %d bytes, expected %d", ErrVerification, written, req.Bytes)
	}

	ok, err := verify(part, req.SHA256)
	if err != nil {
		return fmt.Errorf("verify: %w", err)
	}
	if !ok {
		// Keeping a file that failed its digest invites a later run into
		// resuming from poisoned bytes.
		os.Remove(part)
		return ErrVerification
	}

	if err := os.Rename(part, req.Dest); err != nil {
		return fmt.Errorf("install: %w", err)
	}
	return nil
}

// transfer streams the body into part, appending when resuming.
func transfer(ctx context.Context, req Request, part string, resumeAt int64) (int64, error) {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, req.URL, nil)
	if err != nil {
		return 0, err
	}
	if req.UserAgent != "" {
		httpReq.Header.Set("User-Agent", req.UserAgent)
	}
	if resumeAt > 0 {
		httpReq.Header.Set("Range", fmt.Sprintf("bytes=%d-", resumeAt))
	}

	client := &http.Client{Timeout: 0} // large files; the context carries the deadline
	resp, err := client.Do(httpReq)
	if err != nil {
		return 0, fmt.Errorf("connect: %w", err)
	}
	defer resp.Body.Close()

	appending := false
	switch resp.StatusCode {
	case http.StatusOK:
		// The server ignored the range and is sending the whole file again.
		appending = false
	case http.StatusPartialContent:
		appending = resumeAt > 0
	case http.StatusRequestedRangeNotSatisfiable:
		// Our partial file is stale; start over rather than argue.
		os.Remove(part)
		return 0, fmt.Errorf("resume point rejected by the server; try again")
	default:
		return 0, fmt.Errorf("download failed: %s", strings.TrimSpace(resp.Status))
	}

	flags := os.O_CREATE | os.O_WRONLY
	start := int64(0)
	if appending {
		flags |= os.O_APPEND
		start = resumeAt
	} else {
		flags |= os.O_TRUNC
	}
	f, err := os.OpenFile(part, flags, 0o644)
	if err != nil {
		return 0, fmt.Errorf("open partial file: %w", err)
	}
	defer f.Close()

	total := req.Bytes
	if total == 0 && resp.ContentLength > 0 {
		total = resp.ContentLength + start
	}

	counter := &progressWriter{
		start:    start,
		written:  start,
		total:    total,
		resumed:  appending,
		callback: req.OnProgress,
		lastTick: time.Now(),
		lastSeen: start,
	}

	if _, err := io.Copy(io.MultiWriter(f, counter), resp.Body); err != nil {
		if ctx.Err() != nil {
			// Cancellation keeps the partial file: the user may resume.
			return counter.written, ctx.Err()
		}
		return counter.written, fmt.Errorf("transfer interrupted: %w", err)
	}
	counter.flush()
	return counter.written, nil
}

// progressWriter counts bytes and reports rate without flooding the caller.
type progressWriter struct {
	start    int64
	written  int64
	total    int64
	resumed  bool
	callback func(Progress)

	lastTick time.Time
	lastSeen int64
	rate     float64
}

func (w *progressWriter) Write(p []byte) (int, error) {
	w.written += int64(len(p))
	if time.Since(w.lastTick) >= progressInterval {
		w.flush()
	}
	return len(p), nil
}

func (w *progressWriter) flush() {
	if w.callback == nil {
		return
	}
	now := time.Now()
	elapsed := now.Sub(w.lastTick).Seconds()
	if elapsed > 0 {
		instant := float64(w.written-w.lastSeen) / elapsed
		// Smooth the rate: raw per-chunk speed jumps around too much to show
		// anyone a stable estimate.
		if w.rate == 0 {
			w.rate = instant
		} else {
			w.rate = w.rate*0.7 + instant*0.3
		}
	}
	w.lastTick, w.lastSeen = now, w.written

	p := Progress{Downloaded: w.written, Total: w.total, BytesPerSecond: w.rate, Resumed: w.resumed}
	if w.total > 0 {
		p.Percent = float64(w.written) / float64(w.total) * 100
		if w.rate > 1 {
			secs := float64(w.total-w.written) / w.rate
			p.Remaining = time.Duration(secs) * time.Second
			p.RemainingSecs = int64(secs)
		}
	}
	w.callback(p)
}

func report(req Request, p Progress) {
	if req.OnProgress != nil {
		req.OnProgress(p)
	}
}

// verify hashes a file and compares it with the expected digest.
func verify(path, want string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return false, err
	}
	return strings.EqualFold(hex.EncodeToString(h.Sum(nil)), want), nil
}

// Verify reports whether an installed file still matches its digest.
func Verify(path, want string) (bool, error) { return verify(path, want) }
