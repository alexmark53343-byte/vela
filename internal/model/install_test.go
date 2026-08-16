package model

import (
	"archive/zip"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func makeZip(t *testing.T, entries map[string]string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "archive.zip")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	w := zip.NewWriter(f)
	for name, content := range entries {
		// Write the header directly so deliberately hostile names survive.
		hdr := &zip.FileHeader{Name: name, Method: zip.Deflate}
		e, err := w.CreateHeader(hdr)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestExtractUnpacksAnArchive(t *testing.T) {
	archive := makeZip(t, map[string]string{
		"llama-server.exe": "binary",
		"ggml.dll":         "library",
		"sub/extra.dat":    "data",
	})
	dir := t.TempDir()
	if err := Extract(archive, dir); err != nil {
		t.Fatalf("Extract: %v", err)
	}
	for _, name := range []string{"llama-server.exe", "ggml.dll", filepath.Join("sub", "extra.dat")} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("%s was not extracted: %v", name, err)
		}
	}
}

// TestExtractRefusesToEscapeItsDirectory covers the zip-slip attack: an archive
// entry whose name climbs out of the destination and overwrites something else
// on the machine. A downloaded runtime is exactly the vector for it.
func TestExtractRefusesToEscapeItsDirectory(t *testing.T) {
	for _, hostile := range []string{
		"../escaped.txt",
		"..\\escaped.txt",
		"sub/../../escaped.txt",
		"/absolute.txt",
	} {
		t.Run(hostile, func(t *testing.T) {
			archive := makeZip(t, map[string]string{hostile: "pwned"})
			dir := filepath.Join(t.TempDir(), "dest")
			err := Extract(archive, dir)
			if !errors.Is(err, ErrUnsafeArchive) {
				t.Fatalf("err = %v, want ErrUnsafeArchive for entry %q", err, hostile)
			}
			outside := filepath.Join(filepath.Dir(dir), "escaped.txt")
			if _, statErr := os.Stat(outside); statErr == nil {
				t.Error("a file was written outside the destination directory")
			}
		})
	}
}

func TestFindServerLocatesANestedBinary(t *testing.T) {
	dir := t.TempDir()
	nested := filepath.Join(dir, "build", "bin")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(nested, ServerExecutable)
	if err := os.WriteFile(want, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := FindServer(dir)
	if err != nil {
		t.Fatalf("FindServer: %v", err)
	}
	if got != want {
		t.Errorf("FindServer = %q, want %q", got, want)
	}
}

func TestFindServerReportsAnIncompleteRuntime(t *testing.T) {
	_, err := FindServer(t.TempDir())
	if err == nil || !strings.Contains(err.Error(), ServerExecutable) {
		t.Fatalf("err = %v; a runtime without the server binary must be reported", err)
	}
}
