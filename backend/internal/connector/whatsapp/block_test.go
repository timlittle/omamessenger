package whatsapp

// SetBlocked is driven through a fake device, the way edit_test.go
// drives EditMessage, since the fake is the only way to see what was
// asked without reaching WhatsApp's servers. blockCall and
// fakeDevice.updateBlocklist live here rather than in helpers_test.go,
// which was already close to this repository's line limit, the same
// reasoning organize_test.go's own sendAppState fake follows (see
// device.go and docs/decisions.md): fakeDevice's blockErr and
// blockCalls fields still have to live in the struct itself.

import (
	"context"
	"errors"
	"testing"

	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	"github.com/timlittle/omamessenger/backend/internal/connector"
	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// plainSink implements connector.Sink and nothing else, for a test
// that confirms this connector skips an optional capability (such as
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

// blockCall records one call to updateBlocklist.
type blockCall struct {
	jid   types.JID
	block bool
}

// updateBlocklist records the call and reports blockErr.
func (d *fakeDevice) updateBlocklist(_ context.Context, jid types.JID, block bool) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	d.blockCalls = append(d.blockCalls, blockCall{jid: jid, block: block})

	return d.blockErr
}

// blocklist reports blocklistResult and blocklistErr.
func (d *fakeDevice) blocklist(context.Context) (*types.Blocklist, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	return d.blocklistResult, d.blocklistErr
}

func TestSetBlocked_BlocksAndUnblocks(t *testing.T) {
	t.Parallel()

	dev, _, c := connectedFixture(t)

	if err := c.SetBlocked(t.Context(), directChat, true); err != nil {
		t.Fatal(err)
	}
	if err := c.SetBlocked(t.Context(), directChat, false); err != nil {
		t.Fatal(err)
	}

	if len(dev.blockCalls) != 2 || dev.blockCalls[0].jid != directPeer || !dev.blockCalls[0].block || dev.blockCalls[1].block {
		t.Errorf("blockCalls = %+v, want a block then an unblock of %v", dev.blockCalls, directPeer)
	}
}

func TestSetBlocked_FailsForABadConversationID(t *testing.T) {
	t.Parallel()

	_, _, c := connectedFixture(t)

	err := c.SetBlocked(t.Context(), domain.Conversation{RemoteID: "not-a-jid"}, true)
	if !errors.Is(err, errBadRemoteID) {
		t.Errorf("SetBlocked = %v, want errBadRemoteID", err)
	}
}

func TestSetBlocked_WrapsAWhatsAppError(t *testing.T) {
	t.Parallel()

	dev, _, c := connectedFixture(t)
	dev.blockErr = errors.New("server unavailable")

	if err := c.SetBlocked(t.Context(), directChat, true); !errors.Is(err, dev.blockErr) {
		t.Errorf("SetBlocked = %v, want it to wrap the device's error", err)
	}
}

// TestSyncBlocklist_ReportsEachActiveEntry confirms a sync of the
// account's current blocked contacts reports each active entry
// blocked, skipping an inactive one, so a block made before this run,
// or on another device, starts out agreed here too.
func TestSyncBlocklist_ReportsEachActiveEntry(t *testing.T) {
	t.Parallel()

	dev, sink, c := connectedFixture(t)
	dev.blocklistResult = &types.Blocklist{Items: []types.BlocklistItem{
		{PN: directPeer, Active: true},
		{PN: types.NewJID("15559999999", types.DefaultUserServer), Active: false},
	}}

	c.syncBlocklist(t.Context(), dev, nil, sink)

	blocked, ok := sink.BlockedFor(remoteID(directPeer))
	if !ok || !blocked {
		t.Errorf("BlockedFor(%v) = %v, %v, want true, true", directPeer, blocked, ok)
	}
	if blocked, ok := sink.BlockedFor(remoteID(types.NewJID("15559999999", types.DefaultUserServer))); ok {
		t.Errorf("an inactive entry was reported = %v", blocked)
	}
}

// TestSyncBlocklist_SkipsASinkWithoutBlockReporter confirms this makes
// no request at all when the sink given to this run cannot keep the
// report.
func TestSyncBlocklist_SkipsASinkWithoutBlockReporter(t *testing.T) {
	t.Parallel()

	dev := newFakeDevice()
	dev.blocklistErr = errors.New("must not be called")
	c := connectedTo(dev, plainSink{})

	c.syncBlocklist(t.Context(), dev, nil, plainSink{})
}

// TestHandleBlocklist_ReportsEachChangedContact confirms a live
// blocklist change naming its own changes reports each one, without
// re-fetching the whole list.
func TestHandleBlocklist_ReportsEachChangedContact(t *testing.T) {
	t.Parallel()

	dev, sink, c := connectedFixture(t)
	dev.blocklistErr = errors.New("must not be called")

	c.handleBlocklist(t.Context(), sink, dev, nil, &events.Blocklist{
		Changes: []events.BlocklistChange{{JID: directPeer, Action: events.BlocklistChangeActionBlock}},
	})

	blocked, ok := sink.BlockedFor(remoteID(directPeer))
	if !ok || !blocked {
		t.Errorf("BlockedFor(%v) = %v, %v, want true, true", directPeer, blocked, ok)
	}
}

// TestHandleBlocklist_RefetchesOnAModifyAction confirms a "modify"
// notice, which carries no list of changes of its own, re-fetches the
// whole blocked list instead of guessing at what changed.
func TestHandleBlocklist_RefetchesOnAModifyAction(t *testing.T) {
	t.Parallel()

	dev, sink, c := connectedFixture(t)
	dev.blocklistResult = &types.Blocklist{Items: []types.BlocklistItem{{PN: directPeer, Active: true}}}

	c.handleBlocklist(t.Context(), sink, dev, nil, &events.Blocklist{Action: events.BlocklistActionModify})

	blocked, ok := sink.BlockedFor(remoteID(directPeer))
	if !ok || !blocked {
		t.Errorf("BlockedFor(%v) = %v, %v, want true, true", directPeer, blocked, ok)
	}
}
