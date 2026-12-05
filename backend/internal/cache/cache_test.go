package cache_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/timlittle/omamessenger/backend/internal/cache"
)

// writeBytes returns a fill that writes n bytes and counts its calls.
func writeBytes(n int, calls *int) func(context.Context, string) error {
	return func(_ context.Context, path string) error {
		*calls++
		return os.WriteFile(path, make([]byte, n), 0o600)
	}
}

func TestFetch_FillsOnceAndKeepsFilesPrivate(t *testing.T) {
	t.Parallel()

	dir := filepath.Join(t.TempDir(), "media")
	c := cache.New(dir, 1<<20)
	calls := 0

	path, err := c.Fetch(t.Context(), "m1.jpg", writeBytes(10, &calls))
	if err != nil || filepath.Dir(path) != dir {
		t.Fatalf("Fetch = %q, %v", path, err)
	}

	if again, err := c.Fetch(t.Context(), "m1.jpg", writeBytes(10, &calls)); err != nil || again != path || calls != 1 {
		t.Errorf("second Fetch = %q, %v after %d fills; want the cached file", again, err, calls)
	}

	for p, want := range map[string]os.FileMode{dir: 0o700, path: 0o600} {
		if info, err := os.Stat(p); err != nil || info.Mode().Perm() != want {
			t.Errorf("%s: %v, %v; want %o", p, info.Mode().Perm(), err, want)
		}
	}
}

// TestStats_ReportsBytesHeldAndTheLimit confirms Stats counts the bytes
// actually cached so far against the limit the cache was given, and that
// a cache directory never created yet is simply empty rather than an
// error.
func TestStats_ReportsBytesHeldAndTheLimit(t *testing.T) {
	t.Parallel()

	dir := filepath.Join(t.TempDir(), "media")
	c := cache.New(dir, 1<<20)
	calls := 0

	if bytes, limit, err := c.Stats(); err != nil || bytes != 0 || limit != 1<<20 {
		t.Fatalf("Stats before any fetch = %d, %d, %v; want 0, %d, nil", bytes, limit, err, int64(1<<20))
	}

	if _, err := c.Fetch(t.Context(), "m1.jpg", writeBytes(10, &calls)); err != nil {
		t.Fatal(err)
	}

	if bytes, limit, err := c.Stats(); err != nil || bytes != 10 || limit != 1<<20 {
		t.Errorf("Stats after one fetch = %d, %d, %v; want 10, %d, nil", bytes, limit, err, int64(1<<20))
	}
}

func TestFetch_LeavesNothingWhenFillFails(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	c := cache.New(dir, 1<<20)
	broken := errors.New("offline")

	_, err := c.Fetch(t.Context(), "m1.jpg", func(_ context.Context, path string) error {
		_ = os.WriteFile(path, []byte("partial"), 0o600) // the failure below is what matters
		return broken
	})
	if !errors.Is(err, broken) {
		t.Fatalf("Fetch = %v, want the fill's error", err)
	}

	if entries, _ := os.ReadDir(dir); len(entries) != 0 { // a missing dir reads as empty too
		t.Errorf("left behind %v", entries)
	}
}

func TestFetch_DropsTheLeastRecentlyUsedOverTheLimit(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	c := cache.New(dir, 25)
	calls := 0

	first, _ := c.Fetch(t.Context(), "a", writeBytes(10, &calls))
	second, _ := c.Fetch(t.Context(), "b", writeBytes(10, &calls))
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(first, old, old); err != nil {
		t.Fatal(err)
	}

	if _, err := c.Fetch(t.Context(), "c", writeBytes(10, &calls)); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(first); !os.IsNotExist(err) {
		t.Errorf("the least recently used file was kept: %v", err)
	}

	if _, err := os.Stat(second); err != nil {
		t.Errorf("a recent file was dropped: %v", err)
	}
}

// TestFetch_RefusesAFileLargerThanTheCacheOnItsOwn confirms a single
// fetch whose own bytes already exceed the cache's limit is refused
// outright rather than kept: prune's rule of never dropping the file
// it was just asked to keep means a file larger than the whole limit
// could otherwise never be brought back under it (see
// cache.ErrTooLargeForCache and docs/decisions.md).
func TestFetch_RefusesAFileLargerThanTheCacheOnItsOwn(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	c := cache.New(dir, 25)
	calls := 0

	if _, err := c.Fetch(t.Context(), "huge", writeBytes(26, &calls)); !errors.Is(err, cache.ErrTooLargeForCache) {
		t.Errorf("Fetch() = %v, want ErrTooLargeForCache", err)
	}

	if _, err := os.Stat(filepath.Join(dir, "huge")); !os.IsNotExist(err) {
		t.Error("the oversized file was left in the cache")
	}
}

// TestFetch_StillServesAFileExactlyAtTheLimit confirms the oversized
// check is strictly greater than the limit, not greater-or-equal, so a
// file that exactly fills the cache is still served normally.
func TestFetch_StillServesAFileExactlyAtTheLimit(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	c := cache.New(dir, 25)
	calls := 0

	path, err := c.Fetch(t.Context(), "exact", writeBytes(25, &calls))
	if err != nil {
		t.Fatalf("Fetch() = %v, want a file exactly at the limit accepted", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("Stat(%q) = %v, want the file kept", path, err)
	}
}

// TestAdopt_MovesTheFileInAndServesItWithoutFilling confirms a file
// already on disk is moved into the cache under name, found afterwards
// without the fill func ever running.
func TestAdopt_MovesTheFileInAndServesItWithoutFilling(t *testing.T) {
	t.Parallel()

	src := filepath.Join(t.TempDir(), "sent.jpg")
	if err := os.WriteFile(src, []byte("photo bytes"), 0o600); err != nil {
		t.Fatal(err)
	}

	dir := filepath.Join(t.TempDir(), "media")
	c := cache.New(dir, 1<<20)

	if err := c.Adopt(t.Context(), "m1.jpg", src); err != nil {
		t.Fatalf("Adopt() error = %v", err)
	}

	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Errorf("source file after Adopt = %v, want it moved away", err)
	}

	calls := 0
	path, err := c.Fetch(t.Context(), "m1.jpg", writeBytes(10, &calls))
	if err != nil || calls != 0 {
		t.Fatalf("Fetch() after Adopt = %q, %v, filled %d times; want no fill", path, err, calls)
	}

	got, err := os.ReadFile(path)
	if err != nil || string(got) != "photo bytes" {
		t.Errorf("adopted content = %q, %v, want %q", got, err, "photo bytes")
	}
}

// TestAdopt_ToleratesASourceAlreadyGone confirms adopting a path that no
// longer exists is not an error: the file may already have been cleaned
// up elsewhere before Adopt ran.
func TestAdopt_ToleratesASourceAlreadyGone(t *testing.T) {
	t.Parallel()

	c := cache.New(filepath.Join(t.TempDir(), "media"), 1<<20)
	missing := filepath.Join(t.TempDir(), "gone.jpg")

	if err := c.Adopt(t.Context(), "m1.jpg", missing); err != nil {
		t.Errorf("Adopt() of a missing source = %v, want nil", err)
	}
}

// TestAdopt_PrunesOverItsLimitTheSameAsAFill confirms an adopted file
// counts towards the cache's limit, dropping the least recently used
// file the same as a normal fill would.
func TestAdopt_PrunesOverItsLimitTheSameAsAFill(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	c := cache.New(dir, 15)
	calls := 0

	kept, err := c.Fetch(t.Context(), "a", writeBytes(10, &calls))
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(kept, old, old); err != nil {
		t.Fatal(err)
	}

	src := filepath.Join(t.TempDir(), "b.bin")
	if err := os.WriteFile(src, make([]byte, 10), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := c.Adopt(t.Context(), "b", src); err != nil {
		t.Fatalf("Adopt() error = %v", err)
	}

	if _, err := os.Stat(kept); !os.IsNotExist(err) {
		t.Errorf("the least recently used file was kept after Adopt: %v", err)
	}
}

// TestAdopt_RefreshesModTimeSoAJustAdoptedFileIsNotTreatedAsStale
// confirms an adopted file is treated as used right now, not as old as
// the outgoing copy it came from: an attachment stored hours before it
// was finally sent and adopted must still outlive a file fetched before
// it, the same as a fresh fill would.
func TestAdopt_RefreshesModTimeSoAJustAdoptedFileIsNotTreatedAsStale(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	c := cache.New(dir, 25)
	calls := 0

	// "earlier" is fetched - and so counts as used - before "sent" is
	// adopted, so a true LRU must prefer dropping it first.
	earlier, err := c.Fetch(t.Context(), "earlier", writeBytes(10, &calls))
	if err != nil {
		t.Fatal(err)
	}

	// The outgoing copy was created hours ago, when the user attached it
	// to the message, long before the message was actually sent and its
	// attachment adopted into the cache just now.
	src := filepath.Join(t.TempDir(), "sent.bin")
	if err := os.WriteFile(src, make([]byte, 10), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(src, time.Now().Add(-3*time.Hour), time.Now().Add(-3*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := c.Adopt(t.Context(), "sent", src); err != nil {
		t.Fatalf("Adopt() error = %v", err)
	}

	// A third file pushes the cache over its limit; the least recently
	// used of the first two must go, and that is "earlier", not "sent",
	// which was adopted after it.
	if _, err := c.Fetch(t.Context(), "third", writeBytes(10, &calls)); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(dir, "sent")); err != nil {
		t.Errorf("the attachment adopted after \"earlier\" was dropped instead: %v", err)
	}
	if _, err := os.Stat(earlier); !os.IsNotExist(err) {
		t.Errorf("the least recently used file was kept instead of dropped")
	}
}

// TestAdopt_RejectsNamesOutsideTheCache confirms Adopt validates name
// the same way Fetch does.
func TestAdopt_RejectsNamesOutsideTheCache(t *testing.T) {
	t.Parallel()

	src := filepath.Join(t.TempDir(), "x.bin")
	if err := os.WriteFile(src, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	c := cache.New(t.TempDir(), 1<<20)
	for _, name := range []string{"", "../x", "a/b", "."} {
		if err := c.Adopt(t.Context(), name, src); err == nil {
			t.Errorf("Adopt(%q) succeeded", name)
		}
	}
}

// TestAdopt_RefusesACancelledContext confirms Adopt checks ctx before
// touching the filesystem, the same as Fetch.
func TestAdopt_RefusesACancelledContext(t *testing.T) {
	t.Parallel()

	c := cache.New(t.TempDir(), 1<<20)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if err := c.Adopt(ctx, "m1.jpg", filepath.Join(t.TempDir(), "x.bin")); !errors.Is(err, context.Canceled) {
		t.Errorf("Adopt(cancelled ctx) error = %v, want context.Canceled", err)
	}
}

// TestAdopt_FailsWhenTheDirectoryCannotBeCreated mirrors
// TestFetch_ReportsFilesystemFailures for Adopt's own directory creation.
func TestAdopt_FailsWhenTheDirectoryCannotBeCreated(t *testing.T) {
	t.Parallel()

	src := filepath.Join(t.TempDir(), "x.bin")
	if err := os.WriteFile(src, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	c := cache.New(filepath.Join(blocker, "media"), 1<<20)
	if err := c.Adopt(t.Context(), "m1.jpg", src); err == nil {
		t.Error("Adopt() into a directory that cannot be made succeeded")
	}
}

// TestAdopt_FailsWhenTheDestinationIsNotAPlainFile confirms a rename
// failure that is not "the file is on another device" (os.Rename onto
// an existing directory, say) is reported rather than silently retried
// as a cross-device copy.
func TestAdopt_FailsWhenTheDestinationIsNotAPlainFile(t *testing.T) {
	t.Parallel()

	src := filepath.Join(t.TempDir(), "x.bin")
	if err := os.WriteFile(src, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	c := cache.New(dir, 1<<20)
	if err := os.Mkdir(filepath.Join(dir, "m1.jpg"), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := c.Adopt(t.Context(), "m1.jpg", src); err == nil {
		t.Error("Adopt() onto an existing directory succeeded")
	}
}

func TestFetch_RejectsNamesOutsideTheCache(t *testing.T) {
	t.Parallel()

	c := cache.New(t.TempDir(), 1<<20)
	for _, name := range []string{"", "../x", "a/b", "."} {
		if _, err := c.Fetch(t.Context(), name, func(context.Context, string) error { return nil }); err == nil {
			t.Errorf("Fetch(%q) succeeded", name)
		}
	}
}

// TestFetch_DifferentNamesFillConcurrently confirms a slow fill for one
// file name does not block a fetch for a different name: only two
// fills of the *same* file need to be serialized, not the whole cache.
// A fix that still locks cache-wide would deadlock here, since "slow"
// never releases until "quick" is observed to have finished.
func TestFetch_DifferentNamesFillConcurrently(t *testing.T) {
	t.Parallel()

	c := cache.New(t.TempDir(), 1<<20)
	entered := make(chan struct{})
	release := make(chan struct{})

	slowDone := make(chan error, 1)
	go func() {
		_, err := c.Fetch(t.Context(), "slow", func(_ context.Context, path string) error {
			close(entered)
			<-release

			return os.WriteFile(path, []byte("a"), 0o600)
		})
		slowDone <- err
	}()
	<-entered // the slow fill is now in progress and will not return until release closes

	fastDone := make(chan error, 1)
	go func() {
		_, err := c.Fetch(t.Context(), "quick", writeBytes(1, new(int)))
		fastDone <- err
	}()

	select {
	case err := <-fastDone:
		if err != nil {
			t.Errorf("Fetch(quick) error = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("fetching a different file name blocked behind another file's in-progress fill")
	}

	close(release)
	if err := <-slowDone; err != nil {
		t.Errorf("Fetch(slow) error = %v", err)
	}
}

// TestFetch_SameNameFillsOnceUnderConcurrency confirms two fetches of
// the same file name, started together, still fill it only once: one
// of them wins the per-name lock and fills, and the other, once it
// gets the lock, finds the file already cached. Mutual exclusion makes
// this true regardless of scheduling, so the test needs no artificial
// delay to observe it.
func TestFetch_SameNameFillsOnceUnderConcurrency(t *testing.T) {
	t.Parallel()

	c := cache.New(t.TempDir(), 1<<20)
	var calls atomic.Int32
	start := make(chan struct{})
	errs := make(chan error, 2)

	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			<-start
			_, err := c.Fetch(t.Context(), "m1.jpg", func(_ context.Context, path string) error {
				calls.Add(1)

				return os.WriteFile(path, []byte("a"), 0o600)
			})
			errs <- err
		})
	}

	close(start)
	wg.Wait()
	close(errs)

	for err := range errs {
		if err != nil {
			t.Errorf("Fetch error = %v", err)
		}
	}
	if n := calls.Load(); n != 1 {
		t.Errorf("fill calls = %d, want 1", n)
	}
}

// TestSweepMatching_RemovesOnlyWhatMatches confirms SweepMatching
// removes just the files its match function selects, leaving
// everything else, including a still-filling ".part" file, in place.
func TestSweepMatching_RemovesOnlyWhatMatches(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	c := cache.New(dir, 1<<20)
	for _, name := range []string{"m1.old", "m2.old", "m3.new", "m4.old.part"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	n, err := c.SweepMatching(t.Context(), func(name string) bool {
		return filepath.Ext(name) == ".old"
	})
	if err != nil || n != 2 {
		t.Fatalf("SweepMatching = %d, %v; want 2, nil", n, err)
	}

	for name, wantGone := range map[string]bool{"m1.old": true, "m2.old": true, "m3.new": false, "m4.old.part": false} {
		_, err := os.Stat(filepath.Join(dir, name))
		gone := os.IsNotExist(err)
		if gone != wantGone {
			t.Errorf("%s: gone = %t, want %t", name, gone, wantGone)
		}
	}
}

// TestSweepMatching_MissingDirectoryIsNotAnError confirms a cache that
// was never written to - nothing has ever filled it - sweeps cleanly.
func TestSweepMatching_MissingDirectoryIsNotAnError(t *testing.T) {
	t.Parallel()

	c := cache.New(filepath.Join(t.TempDir(), "media"), 1<<20)

	n, err := c.SweepMatching(t.Context(), func(string) bool { return true })
	if err != nil || n != 0 {
		t.Fatalf("SweepMatching = %d, %v; want 0, nil", n, err)
	}
}

// TestSweepMatching_RefusesACancelledContext confirms SweepMatching
// checks ctx before touching the filesystem.
func TestSweepMatching_RefusesACancelledContext(t *testing.T) {
	t.Parallel()

	c := cache.New(t.TempDir(), 1<<20)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if _, err := c.SweepMatching(ctx, func(string) bool { return true }); !errors.Is(err, context.Canceled) {
		t.Errorf("SweepMatching(cancelled ctx) error = %v, want context.Canceled", err)
	}
}

func TestFetch_ReportsFilesystemFailures(t *testing.T) {
	t.Parallel()

	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	for name, c := range map[string]*cache.Cache{
		"a directory that cannot be made": cache.New(filepath.Join(blocker, "media"), 1<<20),
		"a fill that wrote nothing":       cache.New(t.TempDir(), 1<<20),
	} {
		if _, err := c.Fetch(t.Context(), "m1.jpg", func(context.Context, string) error { return nil }); err == nil {
			t.Errorf("%s: Fetch succeeded", name)
		}
	}
}
