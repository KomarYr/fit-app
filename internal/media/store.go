package media

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
)

// FS is the narrow filesystem seam photo storage needs. A name is a single
// path element inside the configured photo directory; implementations must
// never treat it as an arbitrary path.
type FS interface {
	Write(name string, data []byte) error
	Read(name string) ([]byte, error)
	Remove(name string) error
}

// LocalFS stores photos under one directory using os.Root, which refuses
// names that escape the directory even through symlinks.
type LocalFS struct {
	root *os.Root
}

// NewLocalFS creates dir if needed and opens it as a traversal-safe root.
func NewLocalFS(dir string) (*LocalFS, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, fmt.Errorf("create photo directory: %w", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("open photo directory: %w", err)
	}
	return &LocalFS{root: root}, nil
}

// Close releases the directory handle.
func (l *LocalFS) Close() error {
	return l.root.Close()
}

// Write stores data under name atomically: it writes name.tmp and renames it,
// so a reader never sees a half-written photo.
func (l *LocalFS) Write(name string, data []byte) error {
	if err := validName(name); err != nil {
		return err
	}
	tmp := name + ".tmp"
	f, err := l.root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
	if err != nil {
		return fmt.Errorf("create photo: %w", err)
	}
	n, writeErr := f.Write(data)
	if writeErr == nil && n != len(data) {
		writeErr = io.ErrShortWrite
	}
	if closeErr := f.Close(); writeErr == nil {
		writeErr = closeErr
	}
	if writeErr != nil {
		if removeErr := l.root.Remove(tmp); removeErr != nil && !errors.Is(removeErr, fs.ErrNotExist) {
			return fmt.Errorf("write photo: %w (cleanup temp: %v)", writeErr, removeErr)
		}
		return fmt.Errorf("write photo: %w", writeErr)
	}
	if err := l.root.Rename(tmp, name); err != nil {
		if removeErr := l.root.Remove(tmp); removeErr != nil && !errors.Is(removeErr, fs.ErrNotExist) {
			return fmt.Errorf("rename photo: %w (cleanup temp: %v)", err, removeErr)
		}
		return fmt.Errorf("rename photo: %w", err)
	}
	return nil
}

// Read returns the stored bytes for name.
func (l *LocalFS) Read(name string) ([]byte, error) {
	if err := validName(name); err != nil {
		return nil, err
	}
	data, err := l.root.ReadFile(name)
	if err != nil {
		return nil, fmt.Errorf("read photo: %w", err)
	}
	return data, nil
}

// Remove deletes name; a missing file is already removed.
func (l *LocalFS) Remove(name string) error {
	if err := validName(name); err != nil {
		return err
	}
	if err := l.root.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove photo: %w", err)
	}
	return nil
}

// Store names and stores processed photos. File names are opaque random
// tokens so files can be written before a database row references them and
// cleaned up if that row is never committed.
type Store struct {
	fs       FS
	newToken func() (string, error)
}

// NewStore returns a Store backed by fs.
func NewStore(fs FS) *Store {
	return &Store{fs: fs, newToken: randomToken}
}

func newStoreWithToken(fs FS, newToken func() (string, error)) *Store {
	return &Store{fs: fs, newToken: newToken}
}

// Save writes the main image and thumbnail and returns their stored name. If
// the second write fails, the first file is removed before returning.
func (s *Store) Save(processed Processed) (mainPath, thumbPath string, err error) {
	if len(processed.Main) == 0 || len(processed.Thumb) == 0 {
		return "", "", errors.New("save photo: main and thumbnail are required")
	}
	token, err := s.newToken()
	if err != nil {
		return "", "", fmt.Errorf("save photo: %w", err)
	}
	mainPath = token + ".jpg"
	thumbPath = token + "-thumb.jpg"
	if err := validName(mainPath); err != nil {
		return "", "", fmt.Errorf("save photo: %w", err)
	}
	if err := validName(thumbPath); err != nil {
		return "", "", fmt.Errorf("save photo: %w", err)
	}

	if err := s.fs.Write(mainPath, processed.Main); err != nil {
		return "", "", fmt.Errorf("save photo: %w", err)
	}
	if err := s.fs.Write(thumbPath, processed.Thumb); err != nil {
		if cleanupErr := s.fs.Remove(mainPath); cleanupErr != nil && !errors.Is(cleanupErr, fs.ErrNotExist) {
			return "", "", fmt.Errorf("save photo thumbnail: %w (cleanup main: %v)", err, cleanupErr)
		}
		return "", "", fmt.Errorf("save photo thumbnail: %w", err)
	}
	return mainPath, thumbPath, nil
}

// Read returns the stored bytes for a validated single-element name.
func (s *Store) Read(name string) ([]byte, error) {
	if err := validName(name); err != nil {
		return nil, err
	}
	data, err := s.fs.Read(name)
	if err != nil {
		return nil, fmt.Errorf("read photo: %w", err)
	}
	return data, nil
}

// Remove deletes the named files, attempting all of them and joining errors.
func (s *Store) Remove(names ...string) error {
	var errs []error
	for _, name := range names {
		if err := validName(name); err != nil {
			errs = append(errs, err)
			continue
		}
		if err := s.fs.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, fmt.Errorf("remove photo %q: %w", name, err))
		}
	}
	return errors.Join(errs...)
}

func validName(name string) error {
	if name == "" || name == "." || name == ".." || len(name) > 255 ||
		strings.ContainsAny(name, `/\`) || strings.ContainsRune(name, 0) ||
		!fs.ValidPath(name) {
		return fmt.Errorf("invalid photo name %q", name)
	}
	return nil
}

func randomToken() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generate photo name: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}
