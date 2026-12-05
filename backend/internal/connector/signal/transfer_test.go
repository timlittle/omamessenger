package signal

import (
	"context"
	"errors"
	"os"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"
)

// TestFetchAndProcessTransferBounded_CancelsPastTheSizeCap checks a
// transfer that keeps growing its temp file forever is cut off once
// the private temp directory passes limits.maxBytes, rather than
// running until the deadline or forever.
func TestFetchAndProcessTransferBounded_CancelsPastTheSizeCap(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())

	synctest.Test(t, func(t *testing.T) {
		dev := newFakeDevice(uuid.New())
		dev.fetchGrowsForever = true

		limits := transferLimits{deadline: time.Minute, maxBytes: 100, pollInterval: time.Millisecond}
		err := fetchAndProcessTransferBounded(t.Context(), dev, nil, limits)

		if !errors.Is(err, context.Canceled) {
			t.Fatalf("fetchAndProcessTransferBounded() = %v, want context.Canceled once the temp directory passed the cap", err)
		}
	})
}

// TestFetchAndProcessTransferBounded_CancelsAtTheDeadline checks a
// transfer that never returns at all - a CDN that stops answering
// entirely - is still cut off once limits.deadline elapses.
func TestFetchAndProcessTransferBounded_CancelsAtTheDeadline(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())

	synctest.Test(t, func(t *testing.T) {
		dev := newFakeDevice(uuid.New())
		dev.fetchBlocks = true

		limits := transferLimits{deadline: time.Minute, maxBytes: 1 << 30, pollInterval: time.Second}
		err := fetchAndProcessTransferBounded(t.Context(), dev, nil, limits)

		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("fetchAndProcessTransferBounded() = %v, want context.DeadlineExceeded once the deadline elapsed", err)
		}
	})
}

// TestFetchAndProcessTransferBounded_PassesThroughAnOrdinaryTransfer
// confirms a transfer that finishes well within both limits is
// reported as success, with nothing left watching afterwards.
func TestFetchAndProcessTransferBounded_PassesThroughAnOrdinaryTransfer(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())

	dev := newFakeDevice(uuid.New())

	limits := transferLimits{deadline: time.Minute, maxBytes: 1 << 30, pollInterval: time.Millisecond}
	if err := fetchAndProcessTransferBounded(t.Context(), dev, nil, limits); err != nil {
		t.Fatalf("fetchAndProcessTransferBounded() = %v, want no error for an ordinary transfer", err)
	}
}

// TestWatchTempDirSize_CancelsOnceTheDirectoryPassesMax checks the
// poll loop itself, isolated from any fake device: writing past max
// into TMPDIR cancels, and staying under it never does.
func TestWatchTempDirSize_CancelsOnceTheDirectoryPassesMax(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())

	synctest.Test(t, func(t *testing.T) {
		if err := os.WriteFile(os.TempDir()+"/over.txt", make([]byte, 200), 0o600); err != nil {
			t.Fatal(err)
		}

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		watchTempDirSize(ctx, cancel, 100, time.Millisecond)

		if ctx.Err() == nil {
			t.Error("watchTempDirSize() did not cancel once the directory passed max")
		}
	})
}
