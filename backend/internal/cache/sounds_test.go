package cache_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/timlittle/omamessenger/backend/internal/cache"
)

// TestSoundsPath_UsesTheWavExtension pins the one extension Store
// itself ever writes: a name no development build before this one,
// released or not, ever used for a sound store file (see
// docs/decisions.md).
func TestSoundsPath_UsesTheWavExtension(t *testing.T) {
	t.Parallel()

	s := cache.NewSounds(t.TempDir())

	if got, want := filepath.Ext(s.Path("conversation-1")), ".wav"; got != want {
		t.Errorf("Path() extension = %q, want %q", got, want)
	}
}

func TestSoundsStore_CopiesAndFindsAgain(t *testing.T) {
	t.Parallel()

	dir := filepath.Join(t.TempDir(), "sounds")
	s := cache.NewSounds(dir)

	path, err := s.Store(t.Context(), "conversation-1", strings.NewReader("sound bytes"))
	if err != nil {
		t.Fatalf("Store() error = %v", err)
	}
	if want := s.Path("conversation-1"); path != want {
		t.Errorf("Store() = %q, want %q", path, want)
	}

	got, err := os.ReadFile(path)
	if err != nil || string(got) != "sound bytes" {
		t.Errorf("stored content = %q, %v, want %q", got, err, "sound bytes")
	}

	for p, want := range map[string]os.FileMode{dir: 0o700, path: 0o600} {
		info, err := os.Stat(p)
		if err != nil || info.Mode().Perm() != want {
			t.Errorf("%s mode = %v, %v; want %o", p, info.Mode().Perm(), err, want)
		}
	}
}

func TestSoundsStore_OverwritesTheSameKey(t *testing.T) {
	t.Parallel()

	s := cache.NewSounds(filepath.Join(t.TempDir(), "sounds"))

	if _, err := s.Store(t.Context(), "service-whatsapp", strings.NewReader("first")); err != nil {
		t.Fatalf("first Store() error = %v", err)
	}
	if _, err := s.Store(t.Context(), "service-whatsapp", strings.NewReader("second")); err != nil {
		t.Fatalf("second Store() error = %v", err)
	}

	got, err := os.ReadFile(s.Path("service-whatsapp"))
	if err != nil || string(got) != "second" {
		t.Errorf("stored content = %q, %v, want %q", got, err, "second")
	}
}

// TestSoundsStore_SerializesStoresOfTheSameKey covers the security
// finding directly: two concurrent Store calls for the same key must
// never both be mid-copy to the same ".part" file at once. A
// blockingReader holds the first call open until the test has
// confirmed a second, concurrent call for the same key is still
// waiting, then releases it - proving the lock, not just hoping a
// race would have shown corruption this run.
func TestSoundsStore_SerializesStoresOfTheSameKey(t *testing.T) {
	t.Parallel()

	s := cache.NewSounds(filepath.Join(t.TempDir(), "sounds"))

	started := make(chan struct{})
	resume := make(chan struct{})
	first := &blockingReader{chunk: []byte("first"), started: started, resume: resume}

	firstDone := make(chan error, 1)
	go func() {
		_, err := s.Store(t.Context(), "service-whatsapp", first)
		firstDone <- err
	}()
	<-started

	secondDone := make(chan error, 1)
	go func() {
		_, err := s.Store(t.Context(), "service-whatsapp", strings.NewReader("second"))
		secondDone <- err
	}()

	select {
	case <-secondDone:
		t.Fatal("second Store() for the same key finished while the first was still writing, want it blocked behind the same key's lock")
	case <-time.After(100 * time.Millisecond):
	}

	close(resume)

	if err := <-firstDone; err != nil {
		t.Fatalf("first Store() error = %v", err)
	}
	if err := <-secondDone; err != nil {
		t.Fatalf("second Store() error = %v", err)
	}

	got, err := os.ReadFile(s.Path("service-whatsapp"))
	if err != nil || string(got) != "second" {
		t.Errorf("final content = %q, %v; want %q, the second Store, run only once the first had released the lock", got, err, "second")
	}
}

func TestSoundsRemove_IsNotAnErrorWhenNothingIsStored(t *testing.T) {
	t.Parallel()

	s := cache.NewSounds(filepath.Join(t.TempDir(), "sounds"))

	if err := s.Remove(t.Context(), "never-stored"); err != nil {
		t.Errorf("Remove() of a key never stored = %v, want nil", err)
	}
}

func TestSoundsRemove_DeletesTheStoredFile(t *testing.T) {
	t.Parallel()

	s := cache.NewSounds(filepath.Join(t.TempDir(), "sounds"))

	path, err := s.Store(t.Context(), "conversation-1", strings.NewReader("sound bytes"))
	if err != nil {
		t.Fatalf("Store() error = %v", err)
	}

	if err := s.Remove(t.Context(), "conversation-1"); err != nil {
		t.Fatalf("Remove() error = %v", err)
	}

	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("stat after Remove() = %v, want not exist", err)
	}
}

func TestSoundsStore_RefusesACancelledContext(t *testing.T) {
	t.Parallel()

	s := cache.NewSounds(filepath.Join(t.TempDir(), "sounds"))

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if _, err := s.Store(ctx, "conversation-1", strings.NewReader("bytes")); err == nil {
		t.Error("Store() with a cancelled context = nil error, want one")
	}
}

// TestSoundsSweep_RemovesAnOldStyleRawFile covers the actual security
// finding: an old development build once copied a user's raw chosen
// file straight into the sound store's own directory, under the same
// kind of fixed name Store itself used at the time (see
// docs/decisions.md). Sweep must remove anything in the directory that
// Store itself could not have written - here, simulated with the one
// name every build before this fix ever wrote.
func TestSoundsSweep_RemovesAnOldStyleRawFile(t *testing.T) {
	t.Parallel()

	dir := filepath.Join(t.TempDir(), "sounds")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	stray := filepath.Join(dir, "conversation-1.sound")
	if err := os.WriteFile(stray, []byte("the user's own unvalidated file, never transcoded"), 0o600); err != nil {
		t.Fatal(err)
	}

	s := cache.NewSounds(dir)
	if err := s.Sweep(t.Context()); err != nil {
		t.Fatalf("Sweep() error = %v", err)
	}

	if _, err := os.Stat(stray); !os.IsNotExist(err) {
		t.Errorf("an old-style raw file was kept: %v", err)
	}
}

// TestSoundsSweep_KeepsAStoredSound covers the other side: Sweep must
// never remove a sound actually stored through Store.
func TestSoundsSweep_KeepsAStoredSound(t *testing.T) {
	t.Parallel()

	s := cache.NewSounds(filepath.Join(t.TempDir(), "sounds"))
	path, err := s.Store(t.Context(), "conversation-1", strings.NewReader("sound bytes"))
	if err != nil {
		t.Fatalf("Store() error = %v", err)
	}

	if err := s.Sweep(t.Context()); err != nil {
		t.Fatalf("Sweep() error = %v", err)
	}

	if _, err := os.Stat(path); err != nil {
		t.Errorf("a freshly stored sound was removed by Sweep(): %v", err)
	}
}

// TestSoundsSweep_ToleratesAnAreaNeverCreated confirms sweeping a
// sound store with nothing ever stored in it is not an error.
func TestSoundsSweep_ToleratesAnAreaNeverCreated(t *testing.T) {
	t.Parallel()

	s := cache.NewSounds(filepath.Join(t.TempDir(), "sounds"))
	if err := s.Sweep(t.Context()); err != nil {
		t.Errorf("Sweep() on a fresh area = %v, want nil", err)
	}
}

// TestSoundsSweep_RefusesACancelledContext confirms Sweep checks ctx
// before touching the filesystem.
func TestSoundsSweep_RefusesACancelledContext(t *testing.T) {
	t.Parallel()

	s := cache.NewSounds(filepath.Join(t.TempDir(), "sounds"))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if err := s.Sweep(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("Sweep(cancelled ctx) error = %v, want context.Canceled", err)
	}
}

// TestSoundsScrubLegacy_RebuildsEveryStoredSound covers the security
// finding directly: a sound stored before the S/PDIF fix shipped has
// no kept original to re-transcode, so ScrubLegacy must rebuild the
// stored file itself, and only it - leaving the key still resolvable.
func TestSoundsScrubLegacy_RebuildsEveryStoredSound(t *testing.T) {
	t.Parallel()

	dir := filepath.Join(t.TempDir(), "sounds")
	s := cache.NewSounds(dir)
	path, err := s.Store(t.Context(), "conversation-1", strings.NewReader("legacy bytes"))
	if err != nil {
		t.Fatalf("Store() error = %v", err)
	}

	var rebuilt []string
	rebuild := func(p string) error {
		rebuilt = append(rebuilt, p)
		return os.WriteFile(p, []byte("rebuilt"), 0o600)
	}

	scrubbed, removed, err := s.ScrubLegacy(t.Context(), rebuild)
	if err != nil {
		t.Fatalf("ScrubLegacy() error = %v", err)
	}
	if scrubbed != 1 || removed != 0 {
		t.Errorf("ScrubLegacy() = (%d, %d), want (1, 0)", scrubbed, removed)
	}
	if want := []string{path}; !slices.Equal(rebuilt, want) {
		t.Errorf("rebuild called with %v, want %v", rebuilt, want)
	}

	got, err := os.ReadFile(path)
	if err != nil || string(got) != "rebuilt" {
		t.Errorf("stored content after ScrubLegacy() = %q, %v, want %q", got, err, "rebuilt")
	}
}

// TestSoundsScrubLegacy_RemovesAFileRebuildRefuses covers a corrupt
// stored file: ScrubLegacy must delete it rather than leave it
// resolvable and unscrubbed.
func TestSoundsScrubLegacy_RemovesAFileRebuildRefuses(t *testing.T) {
	t.Parallel()

	dir := filepath.Join(t.TempDir(), "sounds")
	s := cache.NewSounds(dir)
	path, err := s.Store(t.Context(), "conversation-1", strings.NewReader("corrupt"))
	if err != nil {
		t.Fatalf("Store() error = %v", err)
	}

	rebuild := func(string) error { return errors.New("not a valid sound") }

	scrubbed, removed, err := s.ScrubLegacy(t.Context(), rebuild)
	if err != nil {
		t.Fatalf("ScrubLegacy() error = %v", err)
	}
	if scrubbed != 0 || removed != 1 {
		t.Errorf("ScrubLegacy() = (%d, %d), want (0, 1)", scrubbed, removed)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("corrupt file was kept: %v", err)
	}
}

// TestSoundsScrubLegacy_DoesNothingOnASecondCall covers the marker:
// once ScrubLegacy has run to completion, a later start must not
// rescan every stored sound again.
func TestSoundsScrubLegacy_DoesNothingOnASecondCall(t *testing.T) {
	t.Parallel()

	dir := filepath.Join(t.TempDir(), "sounds")
	s := cache.NewSounds(dir)
	if _, err := s.Store(t.Context(), "conversation-1", strings.NewReader("legacy bytes")); err != nil {
		t.Fatalf("Store() error = %v", err)
	}

	calls := 0
	rebuild := func(p string) error {
		calls++
		return os.WriteFile(p, []byte("rebuilt"), 0o600)
	}

	if _, _, err := s.ScrubLegacy(t.Context(), rebuild); err != nil {
		t.Fatalf("first ScrubLegacy() error = %v", err)
	}
	if calls != 1 {
		t.Fatalf("first ScrubLegacy() called rebuild %d times, want 1", calls)
	}

	scrubbed, removed, err := s.ScrubLegacy(t.Context(), rebuild)
	if err != nil {
		t.Fatalf("second ScrubLegacy() error = %v", err)
	}
	if scrubbed != 0 || removed != 0 || calls != 1 {
		t.Errorf("second ScrubLegacy() = (%d, %d), calls = %d, want (0, 0), 1", scrubbed, removed, calls)
	}
}

// TestSoundsScrubLegacy_MarkerSurvivesSweep confirms Sweep, which runs
// before ScrubLegacy on every start, never removes the marker
// ScrubLegacy relies on to skip a later rescan.
func TestSoundsScrubLegacy_MarkerSurvivesSweep(t *testing.T) {
	t.Parallel()

	dir := filepath.Join(t.TempDir(), "sounds")
	s := cache.NewSounds(dir)
	if _, err := s.Store(t.Context(), "conversation-1", strings.NewReader("legacy bytes")); err != nil {
		t.Fatalf("Store() error = %v", err)
	}

	calls := 0
	rebuild := func(p string) error {
		calls++
		return os.WriteFile(p, []byte("rebuilt"), 0o600)
	}
	if _, _, err := s.ScrubLegacy(t.Context(), rebuild); err != nil {
		t.Fatalf("ScrubLegacy() error = %v", err)
	}

	if err := s.Sweep(t.Context()); err != nil {
		t.Fatalf("Sweep() error = %v", err)
	}

	scrubbed, removed, err := s.ScrubLegacy(t.Context(), rebuild)
	if err != nil {
		t.Fatalf("ScrubLegacy() after Sweep() error = %v", err)
	}
	if scrubbed != 0 || removed != 0 || calls != 1 {
		t.Errorf("ScrubLegacy() after Sweep() = (%d, %d), calls = %d, want (0, 0), 1", scrubbed, removed, calls)
	}
}

// TestSoundsScrubLegacy_RefusesACancelledContext confirms ScrubLegacy
// checks ctx before touching the filesystem.
func TestSoundsScrubLegacy_RefusesACancelledContext(t *testing.T) {
	t.Parallel()

	s := cache.NewSounds(filepath.Join(t.TempDir(), "sounds"))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if _, _, err := s.ScrubLegacy(ctx, func(string) error { return nil }); !errors.Is(err, context.Canceled) {
		t.Errorf("ScrubLegacy(cancelled ctx) error = %v, want context.Canceled", err)
	}
}

// TestSoundsScrubLegacy_ToleratesAnAreaNeverCreated confirms scrubbing
// a sound store with nothing ever stored in it is not an error, and
// writes no marker there either, since there is no directory to put
// one in.
func TestSoundsScrubLegacy_ToleratesAnAreaNeverCreated(t *testing.T) {
	t.Parallel()

	s := cache.NewSounds(filepath.Join(t.TempDir(), "sounds"))

	scrubbed, removed, err := s.ScrubLegacy(t.Context(), func(string) error { return nil })
	if err != nil {
		t.Errorf("ScrubLegacy() on a fresh area = %v, want nil", err)
	}
	if scrubbed != 0 || removed != 0 {
		t.Errorf("ScrubLegacy() = (%d, %d), want (0, 0)", scrubbed, removed)
	}
}

// TestSoundsScrubLegacy_SkipsAnyEntryNotOneOfItsOwnWavFiles confirms
// ScrubLegacy only ever calls rebuild for a *.wav file Store itself
// could have written, never for a stray file Sweep would already
// have removed on an earlier start.
func TestSoundsScrubLegacy_SkipsAnyEntryNotOneOfItsOwnWavFiles(t *testing.T) {
	t.Parallel()

	dir := filepath.Join(t.TempDir(), "sounds")
	s := cache.NewSounds(dir)
	if _, err := s.Store(t.Context(), "conversation-1", strings.NewReader("legacy bytes")); err != nil {
		t.Fatalf("Store() error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "conversation-1.sound"), []byte("stray"), 0o600); err != nil {
		t.Fatalf("writing stray file: %v", err)
	}

	var rebuilt []string
	rebuild := func(p string) error {
		rebuilt = append(rebuilt, p)
		return nil
	}

	scrubbed, removed, err := s.ScrubLegacy(t.Context(), rebuild)
	if err != nil {
		t.Fatalf("ScrubLegacy() error = %v", err)
	}
	if scrubbed != 1 || removed != 0 {
		t.Errorf("ScrubLegacy() = (%d, %d), want (1, 0)", scrubbed, removed)
	}
	if want := []string{s.Path("conversation-1")}; !slices.Equal(rebuilt, want) {
		t.Errorf("rebuild called with %v, want %v", rebuilt, want)
	}
}

// TestSoundsScrubLegacy_ReportsAReadDirError covers ScrubLegacy's own
// generic ReadDir failure, distinct from the area never having been
// created at all: the store path exists but is a plain file, so
// listing it fails for root exactly as it would for anyone else.
func TestSoundsScrubLegacy_ReportsAReadDirError(t *testing.T) {
	t.Parallel()

	dir := filepath.Join(t.TempDir(), "sounds")
	if err := os.WriteFile(dir, nil, 0o600); err != nil {
		t.Fatalf("writing a file where the store directory belongs: %v", err)
	}
	s := cache.NewSounds(dir)

	if _, _, err := s.ScrubLegacy(t.Context(), func(string) error { return nil }); err == nil {
		t.Error("ScrubLegacy() with a store path that is a file, not a directory = nil error, want one")
	}
}

// TestSoundsScrubLegacy_ReportsARemovalError covers scrubEntries'
// own failed-removal error: rebuild refuses the file, and removal
// fails because rebuild itself replaced it with a non-empty
// directory - os.Remove refuses that for any caller, root included.
func TestSoundsScrubLegacy_ReportsARemovalError(t *testing.T) {
	t.Parallel()

	dir := filepath.Join(t.TempDir(), "sounds")
	s := cache.NewSounds(dir)
	if _, err := s.Store(t.Context(), "conversation-1", strings.NewReader("corrupt")); err != nil {
		t.Fatalf("Store() error = %v", err)
	}

	rebuild := func(path string) error {
		if err := os.Remove(path); err != nil {
			t.Fatalf("removing stored sound before replacing it: %v", err)
		}
		if err := os.Mkdir(path, 0o700); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(filepath.Join(path, "keep"), nil, 0o600); err != nil {
			t.Fatalf("populating directory: %v", err)
		}

		return errors.New("not a valid sound")
	}

	if _, _, err := s.ScrubLegacy(t.Context(), rebuild); err == nil {
		t.Error("ScrubLegacy() error = nil, want one for removing a non-empty directory")
	}
}

// TestSoundsScrubLegacy_ReportsAWriteMarkerError covers the marker
// write itself failing, once every file has already been rebuilt
// successfully: rebuild leaves a directory at the marker's own path,
// so the write fails for root exactly as for anyone else.
func TestSoundsScrubLegacy_ReportsAWriteMarkerError(t *testing.T) {
	t.Parallel()

	dir := filepath.Join(t.TempDir(), "sounds")
	s := cache.NewSounds(dir)
	if _, err := s.Store(t.Context(), "conversation-1", strings.NewReader("legacy bytes")); err != nil {
		t.Fatalf("Store() error = %v", err)
	}

	// mirrors scrubMarkerName in sounds.go; ScrubLegacy writes its
	// marker at this name once every entry has been handled.
	const scrubMarkerName = ".scrubbed"

	rebuild := func(string) error {
		return os.Mkdir(filepath.Join(dir, scrubMarkerName), 0o700)
	}

	if _, _, err := s.ScrubLegacy(t.Context(), rebuild); err == nil {
		t.Error("ScrubLegacy() error = nil, want one: the marker path is already a directory")
	}
}
