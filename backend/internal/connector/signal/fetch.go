package signal

import (
	"context"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"go.mau.fi/mautrix-signal/pkg/signalmeow/protobuf/signalpb"

	"github.com/timlittle/omamessenger/backend/internal/connector"
	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// fetchTimeout bounds how long an automatic fetch - small enough that
// connector.AutoFetchMaxBytes already keeps it quick - waits for
// Signal's CDN, so a stalled download cannot leave a caller waiting
// forever. A user-requested download instead uses connector.IdleTimeout
// and connector.AbsoluteCeiling, since it may legitimately take far
// longer to arrive in full.
const fetchTimeout = 2 * time.Minute

// signalDownloadPollInterval is how often watchedDownload checks the
// size of the file signalmeow is writing into, to catch a stalled
// transfer or one that has grown past its cap: short enough to catch
// either quickly without meaningfully slowing a normal download.
const signalDownloadPollInterval = 200 * time.Millisecond

// errMediaTooLarge reports a download refused because its declared or
// actual size exceeds the limit that applies to it (see
// connector.ErrMediaTooLarge, which this wraps so every connector's
// too-large fetch is reported under the one shared category). Either
// way this is a permanent failure, never retried.
var errMediaTooLarge = fmt.Errorf("signal: %w", connector.ErrMediaTooLarge)

// rememberAttachment saves ptr as the attachment behind
// conversationRemoteID's messageRemoteID, for a later FetchMedia.
// Best effort, as WhatsApp's saveMediaRef is; a nil ptr is a no-op.
func (c *Connector) rememberAttachment(ctx context.Context, conversationRemoteID, messageRemoteID string, ptr *signalpb.AttachmentPointer) {
	if ptr == nil {
		return
	}

	media := c.mediaFor()
	if media == nil {
		return
	}

	_ = media.putAttachment(ctx, conversationRemoteID, messageRemoteID, ptr, nil)
}

// attachmentFor returns the attachment pointer saved for
// conversationRemoteID's messageRemoteID and its plaintext hash, when
// that is how a backup history import verified it (see
// backupmedia.go), or a nil pointer when none was saved.
func (c *Connector) attachmentFor(ctx context.Context, conversationRemoteID, messageRemoteID string) (*signalpb.AttachmentPointer, []byte) {
	media := c.mediaFor()
	if media == nil {
		return nil, nil
	}

	ptr, plaintextHash, found, err := media.attachment(ctx, conversationRemoteID, messageRemoteID)
	if err != nil || !found {
		return nil, nil
	}

	return ptr, plaintextHash
}

// FetchMedia downloads and decrypts messageRemoteID's attachment to
// path, refusing a declared size already over the limit auto selects
// and capping the bytes actually written the same way every other
// connector's FetchMedia does (see connector.MaxBytes and
// connector.ByteCap). A message imported from history with no
// transit-tier copy at all (older or media-tier-only backups) was
// never remembered with a pointer, so it reports the same "not yet
// implemented" error as an unknown message, rather than panicking on
// a nil pointer.
func (c *Connector) FetchMedia(ctx context.Context, conv domain.Conversation, messageRemoteID, path string, auto bool) error {
	ptr, plaintextHash := c.attachmentFor(ctx, conv.RemoteID, messageRemoteID)
	if ptr == nil {
		return fmt.Errorf("signal: fetch media: %w", errNotImplemented)
	}

	limit := connector.MaxBytes(auto)
	declared := int64(ptr.GetSize())
	if declared > 0 && declared > limit {
		return fmt.Errorf("signal: fetch media: %w", errMediaTooLarge)
	}

	dev, _, err := c.session()
	if err != nil {
		return err
	}

	// Read-write: signalmeow reads the download back to decrypt it in place.
	file, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_RDWR, 0o600)
	if err != nil {
		return fmt.Errorf("signal: fetch media: %w", err)
	}
	defer func() { _ = file.Close() }() // watchedDownload is what matters; a close failure changes nothing

	dl := attachmentDownload{ptr: ptr, plaintextHash: plaintextHash, file: file, maxBytes: connector.ByteCap(declared, limit)}
	if err := watchedDownload(ctx, dev, dl, auto); err != nil {
		removeIfPresent(path)
		return fmt.Errorf("signal: fetch media: %w", err)
	}

	return nil
}

// attachmentDownload bundles everything one watchedDownload call acts
// on - the pointer and plaintext hash FetchMedia already resolved, the
// destination file and its byte cap - so passing all of it through
// does not grow watchedDownload's own argument list further.
type attachmentDownload struct {
	ptr           *signalpb.AttachmentPointer
	plaintextHash []byte
	file          *os.File
	maxBytes      int64
}

// watchedDownload runs dev.downloadAttachment bounded the same way
// every other connector's streamed fetch is. signalmeow writes
// straight into the *os.File it is given - seeking, reading back and
// truncating it to decrypt in place - rather than through an io.Writer
// this package could wrap in a connector.BoundedWriter, and it streams
// the body straight to file rather than buffering it in memory first
// (see go.mau.fi/mautrix-signal's own DownloadAttachment), so the only
// seam left is to watch the file from outside: a goroutine polls its
// own growing size, resetting the idle timer on any growth and
// cancelling the download outright once the size passes dl.maxBytes.
// Because the fake downloader this package tests with writes
// everything in a single call rather than over time, the poll may
// never get a chance to run before downloadAttachment returns, so the
// final size is checked again afterwards as a backstop.
func watchedDownload(ctx context.Context, dev device, dl attachmentDownload, auto bool) error {
	idle, ceiling := fetchTimeout, fetchTimeout
	if !auto {
		idle, ceiling = connector.IdleTimeout, connector.AbsoluteCeiling
	}

	downloadCtx, reset, stop := connector.IdleContext(ctx, idle, ceiling)
	defer stop()

	pollCtx, cancelPoll := context.WithCancel(downloadCtx)
	defer cancelPoll()

	watch := &fileWatch{file: dl.file, maxBytes: dl.maxBytes, reset: reset, stop: stop}
	var wg sync.WaitGroup
	wg.Go(func() { watchFileGrowth(pollCtx, watch) })

	err := dev.downloadAttachment(downloadCtx, dl.ptr, dl.plaintextHash, dl.file)
	cancelPoll()
	wg.Wait()

	if watch.exceeded.Load() {
		return errMediaTooLarge
	}
	if err != nil {
		return err
	}

	info, statErr := dl.file.Stat()
	if statErr == nil && info.Size() > dl.maxBytes {
		return errMediaTooLarge
	}

	return nil
}

// fileWatch bundles what watchFileGrowth and checkFileGrowth act on:
// the file to poll and its cap, the idle-context callbacks that react
// to what polling finds, and whether a poll has already found the
// file over the cap.
type fileWatch struct {
	file     *os.File
	maxBytes int64
	reset    func()
	stop     func()
	exceeded atomic.Bool
}

// watchFileGrowth polls w.file's size every signalDownloadPollInterval
// until ctx is done, calling w.reset whenever the size has grown since
// the last poll (so a legitimately slow but steadily arriving
// download is never cut off just for taking a while), and calling
// w.stop and setting w.exceeded, then returning, the moment the size
// passes w.maxBytes.
func watchFileGrowth(ctx context.Context, w *fileWatch) {
	ticker := time.NewTicker(signalDownloadPollInterval)
	defer ticker.Stop()

	// file was just truncated to 0 by FetchMedia, so that is the right
	// starting point for "has it grown since last poll" - not -1, which
	// would call reset once for free on the very first poll.
	last := int64(0)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			last = checkFileGrowth(w, last)
			if w.exceeded.Load() {
				return
			}
		}
	}
}

// checkFileGrowth stats w.file once, setting w.exceeded and calling
// w.stop when it has grown past w.maxBytes, or calling w.reset when it
// has merely grown since last. It returns the size to compare against
// on the next poll; a failed stat leaves last unchanged, since there
// is nothing new to report.
func checkFileGrowth(w *fileWatch, last int64) int64 {
	info, err := w.file.Stat()
	if err != nil {
		return last
	}

	size := info.Size()
	if size > w.maxBytes {
		w.exceeded.Store(true)
		w.stop()
		return size
	}

	if size != last {
		w.reset()
	}

	return size
}

// removeIfPresent removes path, best effort: there is nothing more
// useful a caller already reporting its own download error can do if
// this fails too.
func removeIfPresent(path string) {
	_ = os.Remove(path) // best effort cleanup; the caller's own download error is what matters
}
