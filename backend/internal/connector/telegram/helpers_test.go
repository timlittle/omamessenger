package telegram

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"log"
	"os"
	"sync"
	"testing"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"

	"github.com/timlittle/omamessenger/backend/internal/connector"
	"github.com/timlittle/omamessenger/backend/internal/connector/connectortest"
	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// captureLog redirects the standard logger to a buffer for the rest of
// t, restoring stderr when it ends, the same way whatsapp's own
// diagnostics_test.go does. It is not run in parallel with anything
// else in this package that logs, so nothing else can write into the
// buffer while it is captured.
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()

	var buf bytes.Buffer
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	return &buf
}

// tinyJPEG returns a tiny, real JPEG, for a test that needs bytes
// imagesafe actually accepts rather than an arbitrary placeholder: a
// sanitizer that only ever saw its own hand-rolled fixtures would
// prove nothing about whether a real image still gets through.
func tinyJPEG(t *testing.T) []byte {
	t.Helper()

	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x * 16), G: uint8(y * 16), B: 100, A: 255})
		}
	}

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatalf("encode tiny JPEG fixture: %v", err)
	}

	return buf.Bytes()
}

// fakeTelegram answers API requests with canned replies, keyed by the
// request's Go type, and records the requests it was sent.
type fakeTelegram struct {
	mu        sync.Mutex
	replies   map[string]bin.Encoder
	sequences map[string][]bin.Encoder
	failures  map[string][]error
	blocked   map[string]bool
	requests  []bin.Encoder
}

// newFakeTelegram returns a fake with no replies; unanswered requests fail.
func newFakeTelegram() *fakeTelegram {
	return &fakeTelegram{
		replies:   map[string]bin.Encoder{},
		sequences: map[string][]bin.Encoder{},
		failures:  map[string][]error{},
		blocked:   map[string]bool{},
	}
}

// replySequence queues responses to request's type, consumed one per
// call in order; once exhausted, Invoke falls back to whatever reply
// was set with reply. Use this where a single request type must answer
// differently across a few calls, such as Telegram reporting its
// difference too long once before a normal one completes the resync.
func (f *fakeTelegram) replySequence(request bin.Encoder, responses ...bin.Encoder) {
	f.mu.Lock()
	defer f.mu.Unlock()

	key := fmt.Sprintf("%T", request)
	f.sequences[key] = append(f.sequences[key], responses...)
}

// failNext makes the next requests of request's type fail with errs, in
// order, before the canned reply is used again.
func (f *fakeTelegram) failNext(request bin.Encoder, errs ...error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	key := fmt.Sprintf("%T", request)
	f.failures[key] = append(f.failures[key], errs...)
}

// reply sets the answer to every request of the same type as request.
func (f *fakeTelegram) reply(request, response bin.Encoder) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.replies[fmt.Sprintf("%T", request)] = response
}

// blockRequest makes every request of request's type hang until its
// context ends rather than ever being answered, so a test can drive a
// real download timeout without an actual network delay.
func (f *fakeTelegram) blockRequest(request bin.Encoder) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.blocked[fmt.Sprintf("%T", request)] = true
}

// Invoke encodes the canned reply and decodes it into output, as the
// network layer would, or waits for ctx to end when blockRequest
// marked this request's type.
func (f *fakeTelegram) Invoke(ctx context.Context, input bin.Encoder, output bin.Decoder) error {
	key := fmt.Sprintf("%T", input)

	f.mu.Lock()
	f.requests = append(f.requests, input)
	blocked := f.blocked[key]
	f.mu.Unlock()

	if blocked {
		<-ctx.Done()
		return ctx.Err()
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	if errs := f.failures[key]; len(errs) > 0 {
		f.failures[key] = errs[1:]
		return errs[0]
	}

	response, ok := f.replies[key]
	if seq := f.sequences[key]; len(seq) > 0 {
		f.sequences[key] = seq[1:]
		response, ok = seq[0], true
	}
	if !ok {
		return fmt.Errorf("fake telegram: no reply for %T", input)
	}

	var b bin.Buffer
	if err := response.Encode(&b); err != nil {
		return err
	}

	return output.Decode(&b)
}

// sent returns the requests received, in order.
func (f *fakeTelegram) sent() []bin.Encoder {
	f.mu.Lock()
	defer f.mu.Unlock()

	return append([]bin.Encoder(nil), f.requests...)
}

// connectedTo returns a connector already signed in to the fake.
func connectedTo(f *fakeTelegram, sink connector.Sink) *Connector {
	c := New(domain.Account{ID: "tg", Service: domain.ServiceTelegram}, "")
	c.connected(tg.NewClient(f), sink)

	return c
}

// connectedAndKnown returns a connector already signed in to the fake,
// with each of remoteIDs already learned, as most tests need before a
// call that resolves a peer from a remote id.
func connectedAndKnown(f *fakeTelegram, sink connector.Sink, remoteIDs ...string) *Connector {
	c := connectedTo(f, sink)
	for _, id := range remoteIDs {
		c.learn(id)
	}

	return c
}

// senderNameCall records one call to recordingSink.SenderName.
type senderNameCall struct {
	accountID, senderRemoteID, name string
}

// remoteIDChangeCall records one call to recordingSink.ConversationRemoteIDChanged.
type remoteIDChangeCall struct {
	accountID, oldRemoteID, newRemoteID string
}

// recordingSink wraps connectortest.Sink, additionally implementing
// connector.SenderNamer and connector.RemoteIDUpgrader, so a test can
// confirm a name this connector learns is also reported as a
// correction for messages already stored under a weaker one, and that
// a placeholder's remote id resolving to its real one is reported as
// an upgrade, neither of which connectortest.Sink alone has any need
// to support since most tests here check only what was reported.
type recordingSink struct {
	*connectortest.Sink
	senderNames []senderNameCall
	remoteIDs   []remoteIDChangeCall
}

// SenderName records the call.
func (s *recordingSink) SenderName(_ context.Context, accountID, senderRemoteID, name string) {
	s.senderNames = append(s.senderNames, senderNameCall{accountID, senderRemoteID, name})
}

// ConversationRemoteIDChanged records the call.
func (s *recordingSink) ConversationRemoteIDChanged(_ context.Context, accountID, oldRemoteID, newRemoteID string) {
	s.remoteIDs = append(s.remoteIDs, remoteIDChangeCall{accountID, oldRemoteID, newRemoteID})
}

// plainSink implements connector.Sink and nothing else, for a test
// that confirms a connector skips an optional capability (such as
// connector.BlockReporter) rather than assuming every sink has it.
type plainSink struct{}

var _ connector.Sink = plainSink{}

func (plainSink) AccountStatus(context.Context, string, string, string)              {}
func (plainSink) Contact(context.Context, domain.Contact)                            {}
func (plainSink) Conversation(context.Context, domain.Conversation)                  {}
func (plainSink) Incoming(context.Context, string, string, domain.Message)           {}
func (plainSink) History(context.Context, string, string, domain.Message)            {}
func (plainSink) Edited(context.Context, string, string, domain.Message)             {}
func (plainSink) Reacted(context.Context, string, string, string, []domain.Reaction) {}
func (plainSink) Deleted(context.Context, string, []string, []string)                {}
func (plainSink) OutgoingStatus(context.Context, string, string, string)             {}
func (plainSink) Typing(context.Context, string, string, string, bool)               {}
func (plainSink) Unread(context.Context, string, string, int)                        {}
func (plainSink) Organized(context.Context, string, string, bool, bool)              {}
func (plainSink) AuthStep(context.Context, string, connector.AuthStep)               {}

// realIngest and its own fixtures, for a test that drives a real
// app.Ingest over a real store instead of connectortest.Sink, live in
// ingest_helpers_test.go, split out of this file to keep neither past
// the project's own file-length limit.
