package store_test

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"path/filepath"
	"testing"

	"github.com/timlittle/omamessenger/backend/internal/domain"
	"github.com/timlittle/omamessenger/backend/internal/store"
)

// fakeLogger records every line Printf formats, so a test can check what
// Open reports without a real *log.Logger.
type fakeLogger struct {
	lines []string
}

// Printf records the formatted line.
func (f *fakeLogger) Printf(format string, v ...any) {
	f.lines = append(f.lines, fmt.Sprintf(format, v...))
}

// openStore opens a fresh database in a temporary directory and closes it
// when the test ends. t is testing.TB rather than *testing.T so a
// benchmark can share this with every other test (see
// BenchmarkMessages_PageOfThumbnails).
func openStore(t testing.TB) *store.Store {
	t.Helper()

	s, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "data", "messages.db"), nil)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})

	return s
}

// addAccount stores a WhatsApp account named after its id.
func addAccount(t testing.TB, s *store.Store, id string) {
	t.Helper()

	account := domain.Account{ID: id, Service: domain.ServiceWhatsApp, Name: id}
	if err := s.UpsertAccount(t.Context(), account); err != nil {
		t.Fatalf("UpsertAccount: %v", err)
	}
}

// addConversation stores a direct conversation whose remote id is "r-" + id.
func addConversation(t testing.TB, s *store.Store, accountID, id, title string) domain.Conversation {
	t.Helper()

	c, created, _, err := s.EnsureConversation(t.Context(), domain.Conversation{
		ID: id, AccountID: accountID, RemoteID: "r-" + id, Title: title, Kind: domain.KindDirect,
	})
	if err != nil || !created {
		t.Fatalf("EnsureConversation(%q) = created %t, %v", id, created, err)
	}

	return c
}

// openChatStore opens a fresh database with one WhatsApp account, "wa",
// and one direct conversation in it, "chat", titled "Chat". Most tests
// need no other account or conversation shape, so this is their usual
// starting point.
func openChatStore(t testing.TB) (*store.Store, domain.Conversation) {
	t.Helper()

	s := openStore(t)
	addAccount(t, s, "wa")

	return s, addConversation(t, s, "wa", "chat", "Chat")
}

// addMessages stores each message, failing the test on any error.
func addMessages(t *testing.T, s *store.Store, messages ...domain.Message) {
	t.Helper()

	for _, m := range messages {
		if _, _, err := s.AddMessage(t.Context(), m); err != nil {
			t.Fatalf("AddMessage(%q): %v", m.ID, err)
		}
	}
}

// ids returns the id of each message, in order.
func ids(messages []domain.Message) []string {
	out := make([]string, len(messages))
	for i, m := range messages {
		out[i] = m.ID
	}

	return out
}

// fakeThumb returns a plain, solid-colour PNG of the given size,
// base64-encoded exactly as domain.Media.Thumb stores one: a real,
// valid preview a test can plant on a message.
func fakeThumb(t testing.TB, width, height int) string {
	t.Helper()

	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, width, height))); err != nil {
		t.Fatalf("encode fake thumbnail: %v", err)
	}

	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

// fakeOversizedThumb returns a base64-encoded, opaque PNG checkerboard
// of the given size: a few kilobytes as PNG - deflate loves its exact,
// tight repetition - but, once imagesafe.Sanitize re-encodes it as
// JPEG, the one shape a DCT-based encoder handles worst, growing to
// several hundred kilobytes at 512x512 and beyond at 1024x1024. This
// is the exact shape a security review found could ride
// sanitizedThumb's own re-encode past domain.MaxInlineThumbLen even
// though CapMedia already confirmed the original bytes fit under it
// (see docs/decisions.md): a plain solid colour like fakeThumb's own,
// or even a smooth gradient, compresses far too well as JPEG to ever
// ride over the cap this way, even at 1024x1024.
func fakeOversizedThumb(t testing.TB, width, height int) string {
	t.Helper()

	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			if (x+y)%2 == 0 {
				img.Set(x, y, color.RGBA{A: 255})
			} else {
				img.Set(x, y, color.RGBA{R: 255, G: 255, B: 255, A: 255})
			}
		}
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode oversized fake thumbnail: %v", err)
	}

	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

// requireThumbDecodesTo fails t unless thumb is valid base64 that
// decodes, as an image, to exactly width by height: the one property
// that survives sanitizedThumb's own re-encode, which no longer
// leaves an already-well-formed thumbnail's bytes unchanged (see
// imagesafe.Reencode and docs/decisions.md).
func requireThumbDecodesTo(t testing.TB, thumb string, width, height int) {
	t.Helper()

	data, err := base64.StdEncoding.DecodeString(thumb)
	if err != nil {
		t.Fatalf("thumbnail is not valid base64: %v", err)
	}

	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width != width || cfg.Height != height {
		t.Fatalf("decoded = %+v, %v; want %dx%d", cfg, err, width, height)
	}
}

// requireThumbReencoded fails t unless err is nil and got - a
// message's own thumbnail, read back after sanitizedThumb's full
// re-encode - is neither empty nor still equal to original, and
// decodes to exactly size (see requireThumbDecodesTo): the one
// guarantee that still holds for a thumbnail that was already
// well-formed, now that its bytes are never left byte-for-byte
// unchanged (see imagesafe.Reencode and docs/decisions.md). size is
// one image.Point, width then height, rather than two separate
// arguments, to stay within this project's own argument-count limit.
func requireThumbReencoded(t testing.TB, got string, err error, original string, size image.Point) {
	t.Helper()

	if err != nil || got == "" || got == original {
		t.Fatalf("thumbnail = %q, %v; want re-encoded, neither empty nor unchanged", got, err)
	}
	requireThumbDecodesTo(t, got, size.X, size.Y)
}
