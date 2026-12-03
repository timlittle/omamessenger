package signal

// Tests for FetchMedia's size-limit and timeout behaviour: the smaller
// cap an automatic fetch gets, the larger one a deliberate click
// allows instead, the actual-bytes backstop behind a sender's own
// declared size, and the idle timeout that bounds a stalled download
// (see fetch.go and connector/limits.go).

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"
	"go.mau.fi/mautrix-signal/pkg/signalmeow/protobuf/signalpb"
	"google.golang.org/protobuf/proto"

	"github.com/timlittle/omamessenger/backend/internal/connector"
	"github.com/timlittle/omamessenger/backend/internal/connector/connectortest"
	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// TestFetchMedia_RefusesAnAutomaticFetchOverTheAutoCap checks that a
// declared size over connector.AutoFetchMaxBytes is refused before
// signalmeow is ever asked to download anything, when auto is true.
func TestFetchMedia_RefusesAnAutomaticFetchOverTheAutoCap(t *testing.T) {
	t.Parallel()

	dev := newFakeDevice(uuid.New())
	media := newTestMediaStore(t)
	c := newTestConnector(dev)
	c.connected(dev, &connectortest.Sink{}, media)
	c.rememberAttachment(t.Context(), "conv1", "msg1", &signalpb.AttachmentPointer{
		ContentType: proto.String("video/mp4"),
		Size:        proto.Uint32(uint32(connector.AutoFetchMaxBytes) + 1),
	})

	path := filepath.Join(t.TempDir(), "out.mp4")
	if err := c.FetchMedia(t.Context(), domain.Conversation{RemoteID: "conv1"}, "msg1", path, true); !errors.Is(err, connector.ErrMediaTooLarge) {
		t.Fatalf("FetchMedia(auto) = %v, want connector.ErrMediaTooLarge", err)
	}
	if dev.downloadedPointer != nil {
		t.Error("FetchMedia(auto) downloaded something over the auto cap")
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("FetchMedia(auto) left a file behind for a refused fetch")
	}
}

// TestFetchMedia_AllowsAUserRequestedFetchOverTheAutoCap confirms the
// same declared size the previous test refuses for an automatic fetch
// is still allowed for a deliberate click: auto false applies
// connector.MaxUserFetchBytes instead.
func TestFetchMedia_AllowsAUserRequestedFetchOverTheAutoCap(t *testing.T) {
	t.Parallel()

	dev := newFakeDevice(uuid.New())
	dev.downloadData = []byte("a whole video, trust me")
	media := newTestMediaStore(t)
	c := newTestConnector(dev)
	c.connected(dev, &connectortest.Sink{}, media)
	c.rememberAttachment(t.Context(), "conv1", "msg1", &signalpb.AttachmentPointer{
		ContentType: proto.String("video/mp4"),
		Size:        proto.Uint32(uint32(connector.AutoFetchMaxBytes) + 1),
	})

	path := filepath.Join(t.TempDir(), "out.mp4")
	if err := c.FetchMedia(t.Context(), domain.Conversation{RemoteID: "conv1"}, "msg1", path, false); err != nil {
		t.Fatalf("FetchMedia(user) = %v, want the declared size over the auto cap still allowed", err)
	}

	if got, err := os.ReadFile(path); err != nil || string(got) != "a whole video, trust me" {
		t.Errorf("downloaded %q, %v, want the bytes written unchanged", got, err)
	}
}

// TestFetchMedia_CapsAStreamLargerThanDeclared checks that a body
// bigger than its own declared size is refused and leaves no file
// behind, even though signalmeow already wrote every byte of it to
// disk before FetchMedia gets to check (see watchedDownload's own doc
// comment for why the cap cannot be enforced through signalmeow's
// writer itself).
func TestFetchMedia_CapsAStreamLargerThanDeclared(t *testing.T) {
	t.Parallel()

	const declared = 500
	dev := newFakeDevice(uuid.New())
	dev.downloadData = bytes.Repeat([]byte{0x42}, int(connector.ByteCap(declared, connector.MaxUserFetchBytes))+1)
	media := newTestMediaStore(t)
	c := newTestConnector(dev)
	c.connected(dev, &connectortest.Sink{}, media)
	c.rememberAttachment(t.Context(), "conv1", "msg1", &signalpb.AttachmentPointer{
		ContentType: proto.String("application/pdf"),
		Size:        proto.Uint32(declared),
	})

	path := filepath.Join(t.TempDir(), "report.pdf")
	if err := c.FetchMedia(t.Context(), domain.Conversation{RemoteID: "conv1"}, "msg1", path, false); !errors.Is(err, connector.ErrMediaTooLarge) {
		t.Fatalf("FetchMedia() = %v, want connector.ErrMediaTooLarge for a stream larger than declared", err)
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("FetchMedia() with an oversized stream left a file behind")
	}
}

// TestFetchMedia_TimesOutWhenSignalNeverAnswers checks that a stalled
// download does not leave a caller waiting forever: it is cut off by
// connector.IdleTimeout, well before connector.AbsoluteCeiling. A
// manual idle cancel reports context.Canceled, not
// context.DeadlineExceeded (see connector.IdleContext).
func TestFetchMedia_TimesOutWhenSignalNeverAnswers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dev := newFakeDevice(uuid.New())
		dev.downloadBlocks = true
		media := newTestMediaStore(t)
		defer func() { _ = media.close() }() // stop its connection-opener goroutine before the bubble ends
		c := newTestConnector(dev)
		c.connected(dev, &connectortest.Sink{}, media)
		c.rememberAttachment(t.Context(), "conv1", "msg1", &signalpb.AttachmentPointer{
			ContentType: proto.String("application/pdf"),
		})

		done := make(chan error, 1)
		path := filepath.Join(t.TempDir(), "report.pdf")
		go func() {
			done <- c.FetchMedia(t.Context(), domain.Conversation{RemoteID: "conv1"}, "msg1", path, false)
		}()

		time.Sleep(connector.IdleTimeout)
		synctest.Wait()

		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Errorf("FetchMedia = %v, want context.Canceled after the idle timeout", err)
			}
		default:
			t.Fatal("FetchMedia did not return once its idle timeout elapsed")
		}
	})
}

// TestFetchMedia_DownloadsNormally confirms an ordinary fetch, with a
// declared size well under either cap, still succeeds.
func TestFetchMedia_DownloadsNormally(t *testing.T) {
	t.Parallel()

	dev := newFakeDevice(uuid.New())
	dev.downloadData = []byte("plaintext bytes")
	media := newTestMediaStore(t)
	c := newTestConnector(dev)
	c.connected(dev, &connectortest.Sink{}, media)
	c.rememberAttachment(t.Context(), "conv1", "msg1", &signalpb.AttachmentPointer{
		ContentType: proto.String("image/jpeg"),
		Size:        proto.Uint32(16),
	})

	path := filepath.Join(t.TempDir(), "out.jpg")
	if err := c.FetchMedia(t.Context(), domain.Conversation{RemoteID: "conv1"}, "msg1", path, false); err != nil {
		t.Fatalf("FetchMedia() error = %v", err)
	}

	if got, err := os.ReadFile(path); err != nil || string(got) != "plaintext bytes" {
		t.Errorf("downloaded %q, %v, want the bytes written unchanged", got, err)
	}
}
