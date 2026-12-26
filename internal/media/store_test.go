package media

import (
	"errors"
	"io/fs"
	"os"
	"strings"
	"testing"
)

type memFS struct {
	files        map[string][]byte
	writes       int
	reads        int
	removals     int
	failWriteAt  int
	failReadErr  error
	failRemoveAt map[string]error
}

func newMemFS() *memFS {
	return &memFS{files: map[string][]byte{}}
}

func (m *memFS) Write(name string, data []byte) error {
	m.writes++
	if m.failWriteAt > 0 && m.writes == m.failWriteAt {
		return errors.New("disk full")
	}
	m.files[name] = append([]byte(nil), data...)
	return nil
}

func (m *memFS) Read(name string) ([]byte, error) {
	m.reads++
	if m.failReadErr != nil {
		return nil, m.failReadErr
	}
	data, ok := m.files[name]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return append([]byte(nil), data...), nil
}

func (m *memFS) Remove(name string) error {
	m.removals++
	if err := m.failRemoveAt[name]; err != nil {
		return err
	}
	delete(m.files, name)
	return nil
}

func TestLocalFSRoundTripAndValidation(t *testing.T) {
	dir := t.TempDir()
	local, err := NewLocalFS(dir)
	if err != nil {
		t.Fatalf("NewLocalFS() error = %v", err)
	}
	defer func() {
		if err := local.Close(); err != nil {
			t.Errorf("Close() error = %v", err)
		}
	}()

	if err := local.Write("photo.jpg", []byte("main")); err != nil {
		t.Fatalf("Write() error = %v", err)
	}
	if _, err := os.Stat(dir + "/photo.jpg.tmp"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("temp file still present after write: %v", err)
	}
	got, err := local.Read("photo.jpg")
	if err != nil {
		t.Fatalf("Read() error = %v", err)
	}
	if string(got) != "main" {
		t.Errorf("Read() = %q, want main", got)
	}

	if err := local.Remove("photo.jpg"); err != nil {
		t.Fatalf("Remove() error = %v", err)
	}
	if _, err := local.Read("photo.jpg"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Read(removed) error = %v, want fs.ErrNotExist", err)
	}
	if err := local.Remove("photo.jpg"); err != nil {
		t.Errorf("Remove(missing) error = %v, want nil", err)
	}

	for _, bad := range []string{"", ".", "..", "../escape.jpg", "sub/photo.jpg", `sub\photo.jpg`, "bad\x00.jpg"} {
		if err := local.Write(bad, []byte("x")); err == nil {
			t.Errorf("Write(%q) error = nil, want invalid name error", bad)
		}
		if _, err := local.Read(bad); err == nil {
			t.Errorf("Read(%q) error = nil, want invalid name error", bad)
		}
		if err := local.Remove(bad); err == nil {
			t.Errorf("Remove(%q) error = nil, want invalid name error", bad)
		}
	}
}

func TestLocalFSRenameFailureCleansTempFile(t *testing.T) {
	dir := t.TempDir()
	local, err := NewLocalFS(dir)
	if err != nil {
		t.Fatalf("NewLocalFS() error = %v", err)
	}
	defer func() {
		if err := local.Close(); err != nil {
			t.Errorf("Close() error = %v", err)
		}
	}()

	// A directory at the destination makes the rename fail after the temp
	// file was fully written.
	if err := os.Mkdir(dir+"/photo.jpg", 0o750); err != nil {
		t.Fatalf("Mkdir() error = %v", err)
	}
	if err := local.Write("photo.jpg", []byte("main")); err == nil {
		t.Fatal("Write() error = nil, want rename error")
	}
	if _, err := os.Stat(dir + "/photo.jpg.tmp"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("temp file left after failed rename: %v", err)
	}
}

func TestStoreSaveReadAndRemove(t *testing.T) {
	fsys := newMemFS()
	store := newStoreWithToken(fsys, func() (string, error) { return "abc123", nil })

	mainPath, thumbPath, err := store.Save(Processed{Main: []byte("main"), Thumb: []byte("thumb")})
	if err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	if mainPath != "abc123.jpg" || thumbPath != "abc123-thumb.jpg" {
		t.Fatalf("Save() paths = %q/%q, want abc123.jpg/abc123-thumb.jpg", mainPath, thumbPath)
	}
	if fsys.writes != 2 {
		t.Errorf("writes = %d, want 2", fsys.writes)
	}
	if got, err := store.Read(mainPath); err != nil || string(got) != "main" {
		t.Errorf("Read(main) = %q, %v; want main, nil", got, err)
	}
	if got, err := store.Read(thumbPath); err != nil || string(got) != "thumb" {
		t.Errorf("Read(thumb) = %q, %v; want thumb, nil", got, err)
	}
	if err := store.Remove(mainPath, thumbPath); err != nil {
		t.Fatalf("Remove() error = %v", err)
	}
	if len(fsys.files) != 0 {
		t.Errorf("files remaining after Remove = %d, want 0", len(fsys.files))
	}
	if _, err := store.Read(mainPath); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Read(removed) error = %v, want fs.ErrNotExist", err)
	}
	// Removing again is idempotent.
	if err := store.Remove(mainPath, thumbPath); err != nil {
		t.Errorf("Remove() again error = %v, want nil", err)
	}
}

func TestStoreSaveCleansFirstFileWhenThumbnailFails(t *testing.T) {
	fsys := newMemFS()
	fsys.failWriteAt = 2
	store := newStoreWithToken(fsys, func() (string, error) { return "abc123", nil })

	if _, _, err := store.Save(Processed{Main: []byte("main"), Thumb: []byte("thumb")}); err == nil {
		t.Fatal("Save() error = nil, want thumbnail write error")
	}
	if len(fsys.files) != 0 {
		t.Fatalf("files left after failed Save = %d, want 0 (main cleaned up)", len(fsys.files))
	}
	if fsys.removals != 1 {
		t.Errorf("removals = %d, want 1", fsys.removals)
	}
}

func TestStoreSaveReportsCleanupFailureAfterThumbnailFailure(t *testing.T) {
	fsys := newMemFS()
	fsys.failWriteAt = 2
	fsys.failRemoveAt = map[string]error{"abc123.jpg": errors.New("file is locked")}
	store := newStoreWithToken(fsys, func() (string, error) { return "abc123", nil })

	_, _, err := store.Save(Processed{Main: []byte("main"), Thumb: []byte("thumb")})
	if err == nil || !strings.Contains(err.Error(), "cleanup main: file is locked") {
		t.Fatalf("Save() error = %v, want thumbnail failure plus cleanup error", err)
	}
	if fsys.removals != 1 {
		t.Errorf("removals = %d, want 1 cleanup attempt", fsys.removals)
	}
	if _, ok := fsys.files["abc123.jpg"]; !ok {
		t.Error("failed removal should have left the main file for the caller to see in the error")
	}
}

func TestStoreSaveFirstWriteFailureLeavesNothing(t *testing.T) {
	fsys := newMemFS()
	fsys.failWriteAt = 1
	store := newStoreWithToken(fsys, func() (string, error) { return "abc123", nil })

	if _, _, err := store.Save(Processed{Main: []byte("main"), Thumb: []byte("thumb")}); err == nil {
		t.Fatal("Save() error = nil, want write error")
	}
	if len(fsys.files) != 0 || fsys.removals != 0 {
		t.Errorf("files = %d removals = %d, want 0/0", len(fsys.files), fsys.removals)
	}
}

func TestStoreSaveRejectsEmptyOutput(t *testing.T) {
	fsys := newMemFS()
	store := newStoreWithToken(fsys, func() (string, error) { return "abc123", nil })
	for _, tc := range []struct {
		name string
		p    Processed
	}{
		{name: "no main", p: Processed{Thumb: []byte("t")}},
		{name: "no thumb", p: Processed{Main: []byte("m")}},
	} {
		if _, _, err := store.Save(tc.p); err == nil {
			t.Errorf("Save(%s) error = nil, want error", tc.name)
		}
	}
	if fsys.writes != 0 {
		t.Errorf("writes = %d, want 0", fsys.writes)
	}
}

func TestStoreSaveRejectsUnsafeGeneratedName(t *testing.T) {
	for _, token := range []string{"../escape", "sub/token", `sub\token`, "bad\x00token"} {
		fsys := newMemFS()
		store := newStoreWithToken(fsys, func() (string, error) { return token, nil })
		if _, _, err := store.Save(Processed{Main: []byte("m"), Thumb: []byte("t")}); err == nil {
			t.Errorf("Save(token %q) error = nil, want unsafe name error", token)
		}
		if fsys.writes != 0 {
			t.Errorf("Save(token %q) writes = %d, want 0", token, fsys.writes)
		}
	}
}

func TestStoreSaveReturnsTokenFailure(t *testing.T) {
	fsys := newMemFS()
	store := newStoreWithToken(fsys, func() (string, error) { return "", errors.New("no entropy") })
	if _, _, err := store.Save(Processed{Main: []byte("m"), Thumb: []byte("t")}); err == nil || !strings.Contains(err.Error(), "no entropy") {
		t.Fatalf("Save() error = %v, want token failure", err)
	}
	if fsys.writes != 0 {
		t.Errorf("writes = %d, want 0", fsys.writes)
	}
}

func TestStoreReadRejectsBadNames(t *testing.T) {
	fsys := newMemFS()
	store := newStoreWithToken(fsys, func() (string, error) { return "abc", nil })
	for _, name := range []string{"", ".", "..", "../x.jpg", "dir/x.jpg", `dir\x.jpg`, "bad\x00.jpg"} {
		if _, err := store.Read(name); err == nil {
			t.Errorf("Read(%q) error = nil, want invalid name error", name)
		}
	}
	if fsys.reads != 0 {
		t.Errorf("underlying reads = %d, want 0", fsys.reads)
	}
}

func TestStoreReadMissingPreservesNotExist(t *testing.T) {
	fsys := newMemFS()
	store := newStoreWithToken(fsys, func() (string, error) { return "abc", nil })
	if _, err := store.Read("missing.jpg"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Read(missing) error = %v, want fs.ErrNotExist", err)
	}
}

func TestStoreRemoveAttemptsEveryName(t *testing.T) {
	fsys := newMemFS()
	fsys.files["a.jpg"] = []byte("a")
	fsys.files["b.jpg"] = []byte("b")
	fsys.failRemoveAt = map[string]error{"a.jpg": errors.New("permission denied")}
	store := newStoreWithToken(fsys, func() (string, error) { return "abc", nil })

	err := store.Remove("a.jpg", "b.jpg")
	if err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Fatalf("Remove() error = %v, want permission error", err)
	}
	if _, ok := fsys.files["b.jpg"]; ok {
		t.Error("b.jpg was not removed after a.jpg failed")
	}
}

func TestStoreRemoveRejectsBadNamesAndJoinsErrors(t *testing.T) {
	fsys := newMemFS()
	fsys.files["a.jpg"] = []byte("a")
	fsys.files["b.jpg"] = []byte("b")
	fsys.failRemoveAt = map[string]error{
		"a.jpg": errors.New("permission denied"),
		"b.jpg": errors.New("file is locked"),
	}
	store := newStoreWithToken(fsys, func() (string, error) { return "abc", nil })

	err := store.Remove("../escape.jpg", "a.jpg", "b.jpg")
	if err == nil {
		t.Fatal("Remove() error = nil, want joined errors")
	}
	for _, want := range []string{"invalid photo name", "permission denied", "file is locked"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("Remove() error = %v, want it to contain %q", err, want)
		}
	}
	if fsys.removals != 2 {
		t.Errorf("underlying removals = %d, want 2 valid names attempted", fsys.removals)
	}
}

func TestNewStoreUsesRandomHexNames(t *testing.T) {
	fsys := newMemFS()
	store := NewStore(fsys)
	mainA, thumbA, err := store.Save(Processed{Main: []byte("m1"), Thumb: []byte("t1")})
	if err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	mainB, _, err := store.Save(Processed{Main: []byte("m2"), Thumb: []byte("t2")})
	if err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	if mainA == mainB {
		t.Fatalf("two saves reused name %q", mainA)
	}
	if len(mainA) != len("0123456789abcdef0123456789abcdef.jpg") {
		t.Fatalf("main name length = %d, want 36", len(mainA))
	}
	token := strings.TrimSuffix(mainA, ".jpg")
	if thumbA != token+"-thumb.jpg" {
		t.Errorf("thumb name = %q, want %q", thumbA, token+"-thumb.jpg")
	}
	if len(token) != 32 {
		t.Fatalf("token length = %d, want 32 hex chars", len(token))
	}
	for _, r := range token {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			t.Errorf("token %q has non-lowercase-hex rune %q", token, r)
		}
	}
}
