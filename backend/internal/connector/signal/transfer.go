package signal

import (
	"context"
	"os"
	"sync"
	"time"

	"go.mau.fi/mautrix-signal/pkg/signalmeow"
)

// historyTransferDeadline bounds how long one history import's
// transfer may run before it is cancelled outright: generous for a
// slow link, short enough that a stalled transfer does not block Run
// forever.
const historyTransferDeadline = 30 * time.Minute

// historyTransferMaxBytes bounds how large the transfer archive may
// grow in the helper's own temp directory before the transfer is
// cancelled. Signal's own apps do not publish a transfer size limit,
// so this is chosen generously - comfortably over even a large
// account's full history - while still well short of filling a
// reasonable disk if a transfer never finishes.
const historyTransferMaxBytes = 4 << 30 // 4 GiB

// historyTransferPollInterval is how often the running transfer's temp
// directory size is checked against historyTransferMaxBytes.
const historyTransferPollInterval = 5 * time.Second

// transferLimits bounds one history transfer, split out from the
// named constants above so a test can use far smaller values than
// production.
type transferLimits struct {
	deadline     time.Duration
	maxBytes     int64
	pollInterval time.Duration
}

// productionTransferLimits are the limits importHistory applies to a
// real transfer.
var productionTransferLimits = transferLimits{
	deadline:     historyTransferDeadline,
	maxBytes:     historyTransferMaxBytes,
	pollInterval: historyTransferPollInterval,
}

// fetchAndProcessTransferBounded downloads and imports meta's archive,
// cancelling the download once limits.deadline passes or the private
// temp directory - os.TempDir, redirected to the helper's own data
// directory at startup; see main.go's setUpTempDir - grows past
// limits.maxBytes. signalmeow's own download carries this context
// through to its HTTP request, so cancelling it aborts the transfer
// rather than only abandoning the wait for it.
func fetchAndProcessTransferBounded(ctx context.Context, dev device, meta *signalmeow.TransferArchiveMetadata, limits transferLimits) error {
	ctx, cancel := context.WithTimeout(ctx, limits.deadline)
	defer cancel()

	watchCtx, stopWatch := context.WithCancel(ctx)
	defer stopWatch()

	var wg sync.WaitGroup
	wg.Go(func() { watchTempDirSize(watchCtx, cancel, limits.maxBytes, limits.pollInterval) })

	err := dev.fetchAndProcessTransfer(ctx, meta)
	stopWatch()
	wg.Wait()

	return err
}

// watchTempDirSize polls os.TempDir()'s total size every interval
// until ctx is done, calling cancel the moment it passes max. A
// stalled or endless transfer cannot otherwise be stopped from outside
// signalmeow's own io.Copy (see backup.go in the module cache).
func watchTempDirSize(ctx context.Context, cancel context.CancelFunc, max int64, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if tempDirSize() > max {
				cancel()
				return
			}
		}
	}
}

// tempDirSize sums every regular file's size directly under
// os.TempDir(), best effort: a file that disappears mid-read is simply
// skipped rather than reported as an error, since this is only ever
// used to decide whether to cancel a download, never to account for
// disk space precisely.
func tempDirSize() int64 {
	entries, err := os.ReadDir(os.TempDir())
	if err != nil {
		return 0
	}

	var total int64
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		total += info.Size()
	}

	return total
}
