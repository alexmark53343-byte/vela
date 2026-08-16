package model

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// ErrUnsafeArchive means an archive tried to write outside its destination.
var ErrUnsafeArchive = errors.New("archive contains an unsafe path")

// maxArchiveBytes caps what a runtime archive may expand to. A pinned download
// should never approach it; the limit exists so a substituted archive cannot
// fill the disk.
const maxArchiveBytes = 2 << 30

// Extract unpacks a zip into dir.
//
// Every entry name is resolved and checked to land inside dir. An archive entry
// called "..\..\Windows\System32\x.dll" is a real attack against every
// extractor that trusts the name it is given, and a downloaded runtime is
// exactly the sort of thing that would carry one.
func Extract(archivePath, dir string) error {
	r, err := zip.OpenReader(archivePath)
	if err != nil {
		return fmt.Errorf("open archive: %w", err)
	}
	defer r.Close()

	root, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}

	var total int64
	for _, entry := range r.File {
		// Zip stores forward slashes; normalise before resolving.
		name := strings.ReplaceAll(entry.Name, "\\", "/")
		if strings.HasPrefix(name, "/") || strings.Contains(name, "..") {
			return fmt.Errorf("%w: %q", ErrUnsafeArchive, entry.Name)
		}
		target := filepath.Join(root, filepath.FromSlash(name))
		rel, err := filepath.Rel(root, target)
		if err != nil || strings.HasPrefix(rel, "..") {
			return fmt.Errorf("%w: %q", ErrUnsafeArchive, entry.Name)
		}

		if entry.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if mode := entry.Mode(); mode&os.ModeSymlink != 0 {
			// A symlink in a runtime archive has no legitimate purpose and is
			// another way out of the destination directory.
			return fmt.Errorf("%w: symlink %q", ErrUnsafeArchive, entry.Name)
		}

		total += int64(entry.UncompressedSize64)
		if total > maxArchiveBytes {
			return fmt.Errorf("archive expands to more than %d bytes", maxArchiveBytes)
		}

		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := writeEntry(entry, target); err != nil {
			return err
		}
	}
	return nil
}

func writeEntry(entry *zip.File, target string) error {
	src, err := entry.Open()
	if err != nil {
		return fmt.Errorf("read %s: %w", entry.Name, err)
	}
	defer src.Close()

	dst, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return fmt.Errorf("write %s: %w", entry.Name, err)
	}
	defer dst.Close()

	if _, err := io.Copy(dst, io.LimitReader(src, maxArchiveBytes)); err != nil {
		return fmt.Errorf("extract %s: %w", entry.Name, err)
	}
	return nil
}

// ServerExecutable is the binary Vela runs for inference.
const ServerExecutable = "llama-server.exe"

// FindServer locates the inference binary inside an extracted runtime, which
// some builds place in a nested folder.
func FindServer(dir string) (string, error) {
	direct := filepath.Join(dir, ServerExecutable)
	if _, err := os.Stat(direct); err == nil {
		return direct, nil
	}
	var found string
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || found != "" || d.IsDir() {
			return nil
		}
		if strings.EqualFold(d.Name(), ServerExecutable) {
			found = path
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if found == "" {
		return "", fmt.Errorf("%s not found in the installed runtime", ServerExecutable)
	}
	return found, nil
}
