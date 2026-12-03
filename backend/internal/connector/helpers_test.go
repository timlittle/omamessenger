package connector_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"testing"

	"github.com/timlittle/omamessenger/backend/internal/connector"
	"github.com/timlittle/omamessenger/backend/internal/connector/connectortest"
	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// onePixelPNG returns a tiny, real PNG, for a test that needs bytes
// imagesafe actually accepts rather than an arbitrary placeholder.
func onePixelPNG() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	img.Set(0, 0, color.RGBA{R: 200, G: 100, B: 50, A: 255})

	var buf bytes.Buffer
	_ = png.Encode(&buf, img)

	return buf.Bytes()
}

// fastSolidJPEG encodes a single flat colour as a baseline JPEG of
// the given size, filled with one draw.Draw call rather than a
// per-pixel loop: fast enough to build a real, multi-megapixel photo
// fixture - larger than imagesafe.FullImage accepts, so a test can
// prove SanitizeOutgoingImage(File) is wired to imagesafe.Outgoing,
// not FullImage - without a multi-second test.
func fastSolidJPEG(width, height int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{R: 128, G: 64, B: 32, A: 255}), image.Point{}, draw.Src)

	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90})

	return buf.Bytes()
}

// fakeConnector runs the run function, or blocks until cancelled when it
// is nil, and records what it was asked to send.
type fakeConnector struct {
	id   string
	run  func(ctx context.Context) error
	sent []string
}

func (c *fakeConnector) Account() domain.Account {
	return domain.Account{ID: c.id, Service: domain.ServiceWhatsApp, Name: c.id}
}

func (c *fakeConnector) Run(ctx context.Context, _ connector.Sink) error {
	if c.run != nil {
		return c.run(ctx)
	}

	<-ctx.Done()

	return nil
}

func (c *fakeConnector) Send(_ context.Context, _ domain.Conversation, m domain.Message) error {
	c.sent = append(c.sent, m.ID)

	return nil
}

func (c *fakeConnector) MarkRead(context.Context, domain.Conversation) error {
	return nil
}

// signingIn is a connector that signs in, recording what it was given.
type signingIn struct {
	fakeConnector
	answers []string
}

func (c *signingIn) SubmitAuth(_ context.Context, step, value string) error {
	c.answers = append(c.answers, step+"="+value)

	return nil
}

// withHistory is a connector that loads older history, recording where
// from, and says it found count messages.
type withHistory struct {
	fakeConnector
	from  []string
	count int
}

func (c *withHistory) LoadOlder(_ context.Context, _ domain.Conversation, beforeRemoteID string, _ int) (int, error) {
	c.from = append(c.from, beforeRemoteID)

	return c.count, nil
}

// withMedia is a connector that downloads media, recording which message
// and where to.
type withMedia struct {
	fakeConnector
	fetched []string
}

func (c *withMedia) FetchMedia(_ context.Context, _ domain.Conversation, messageRemoteID, path string, _ bool) error {
	c.fetched = append(c.fetched, messageRemoteID+" "+path)

	return nil
}

// withRefresh is a connector that re-reports messages, recording which
// ones it was asked for.
type withRefresh struct {
	fakeConnector
	asked [][]string
}

func (c *withRefresh) RefreshMessages(_ context.Context, _ domain.Conversation, remoteIDs []string) error {
	c.asked = append(c.asked, remoteIDs)

	return nil
}

// withOrganizer is a connector that pins and archives, recording what it
// was asked.
type withOrganizer struct {
	fakeConnector
	pinned   []bool
	archived []bool
}

func (c *withOrganizer) SetPinned(_ context.Context, _ domain.Conversation, pinned bool) error {
	c.pinned = append(c.pinned, pinned)

	return nil
}

func (c *withOrganizer) SetArchived(_ context.Context, _ domain.Conversation, archived bool) error {
	c.archived = append(c.archived, archived)

	return nil
}

// withArchiveUnpinner is a connector that organizes and also unpins a
// conversation when it archives it, the capability WhatsApp's own
// connector reports; see connector.ArchiveUnpinner.
type withArchiveUnpinner struct {
	withOrganizer
}

func (c *withArchiveUnpinner) UnpinsOnArchive() bool {
	return true
}

// withReactor is a connector that reacts to messages, recording what it
// was asked to set.
type withReactor struct {
	fakeConnector
	reacted []string
}

func (c *withReactor) React(_ context.Context, _ domain.Conversation, messageRemoteID, emoji string) error {
	c.reacted = append(c.reacted, messageRemoteID+" "+emoji)

	return nil
}

// withVoter is a connector that casts votes in polls, recording what it
// was asked to vote for.
type withVoter struct {
	fakeConnector
	voted []string
}

func (c *withVoter) Vote(_ context.Context, _ domain.Conversation, messageRemoteID string, optionIDs []string) error {
	c.voted = append(c.voted, fmt.Sprintf("%s %v", messageRemoteID, optionIDs))

	return nil
}

// withSenderReactor is a connector that needs the app's own record of a
// message's sender to react to it, recording what it was asked for so
// Manager.React's test can confirm it reached ReactAs, not React.
type withSenderReactor struct {
	withReactor
	reactedAs []string
}

func (c *withSenderReactor) ReactAs(_ context.Context, _ domain.Conversation, messageRemoteID, messageSenderID, emoji string) error {
	c.reactedAs = append(c.reactedAs, messageRemoteID+" "+messageSenderID+" "+emoji)

	return nil
}

// withSenderVoter is withSenderReactor's own counterpart for voting,
// recording what it was asked for so Manager.Vote's test can confirm it
// reached VoteAs, not Vote.
type withSenderVoter struct {
	withVoter
	votedAs []string
}

func (c *withSenderVoter) VoteAs(_ context.Context, _ domain.Conversation, messageRemoteID, messageSenderID string, optionIDs []string) error {
	c.votedAs = append(c.votedAs, fmt.Sprintf("%s %s %v", messageRemoteID, messageSenderID, optionIDs))

	return nil
}

// withSenderMediaFetcher is withSenderReactor's own counterpart for
// fetching media, recording what it was asked for so Manager.FetchMedia's
// test can confirm it reached FetchMediaAs, not FetchMedia.
type withSenderMediaFetcher struct {
	withMedia
	fetchedAs []string
}

func (c *withSenderMediaFetcher) FetchMediaAs(_ context.Context, _ domain.Conversation, messageRemoteID, messageSenderID string, dest connector.MediaDestination) error {
	c.fetchedAs = append(c.fetchedAs, messageRemoteID+" "+messageSenderID+" "+dest.Path)

	return nil
}

// withDeleter is a connector that deletes messages, recording what it
// was asked to delete.
type withDeleter struct {
	fakeConnector
	deleted []string
}

func (c *withDeleter) DeleteMessages(_ context.Context, _ domain.Conversation, ids []string, forEveryone bool) error {
	c.deleted = append(c.deleted, fmt.Sprintf("%v %t", ids, forEveryone))

	return nil
}

// withEditor is a connector that edits sent messages, recording what it
// was asked to change.
type withEditor struct {
	fakeConnector
	edited []string
}

func (c *withEditor) EditMessage(_ context.Context, _ domain.Conversation, messageRemoteID, newText string, mentions []domain.Mention) error {
	c.edited = append(c.edited, fmt.Sprintf("%s %q %v", messageRemoteID, newText, mentions))

	return nil
}

// withBlocker is a connector that blocks and unblocks contacts,
// recording what it was asked to set.
type withBlocker struct {
	fakeConnector
	blocked []bool
}

func (c *withBlocker) SetBlocked(_ context.Context, _ domain.Conversation, blocked bool) error {
	c.blocked = append(c.blocked, blocked)

	return nil
}

// withSpamReporter is a connector that reports conversations as spam,
// recording how many times it was asked.
type withSpamReporter struct {
	fakeConnector
	reported int
}

func (c *withSpamReporter) ReportSpam(_ context.Context, _ domain.Conversation) error {
	c.reported++

	return nil
}

// withLogout is a connector that can unlink itself from its service,
// recording whether it was asked to and reporting logoutErr.
type withLogout struct {
	fakeConnector
	loggedOut bool
	logoutErr error
}

func (c *withLogout) Logout(context.Context) error {
	c.loggedOut = true

	return c.logoutErr
}

// accountList records upserted account ids, failing when err is set.
type accountList struct {
	ids []string
	err error
}

func (a *accountList) UpsertAccount(_ context.Context, account domain.Account) error {
	a.ids = append(a.ids, account.ID)

	return a.err
}

// errBroken is the failure fake connectors return.
var errBroken = errors.New("broken")

// startManager starts connectors with a recording sink and stops them when the
// test ends.
func startManager(t *testing.T, ctx context.Context, connectors ...connector.Connector) (*connector.Manager, *connectortest.Sink) {
	t.Helper()

	m, err := connector.NewManager(connectors...)
	if err != nil {
		t.Fatal(err)
	}

	sink := &connectortest.Sink{}
	if err := m.Register(ctx, &accountList{}); err != nil {
		t.Fatal(err)
	}
	if err := m.Start(ctx, sink); err != nil {
		t.Fatal(err)
	}

	return m, sink
}

// wantDims fails t unless width and height equal wantWidth and wantHeight,
// for a test confirming ReencodeImageFile's own verified dimensions.
func wantDims(t *testing.T, width, height, wantWidth, wantHeight int) {
	t.Helper()

	if width != wantWidth || height != wantHeight {
		t.Errorf("dimensions = %dx%d, want %dx%d", width, height, wantWidth, wantHeight)
	}
}
