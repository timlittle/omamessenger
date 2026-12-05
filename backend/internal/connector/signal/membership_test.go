package signal

// membership_test.go covers the group member guard in membership.go:
// a security review's finding that signalmeow derives a group
// message's chat purely from the sender-supplied group master key,
// with no membership check of its own.

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.mau.fi/mautrix-signal/pkg/signalmeow"
	"go.mau.fi/mautrix-signal/pkg/signalmeow/events"
	"go.mau.fi/mautrix-signal/pkg/signalmeow/protobuf/signalpb"
	"go.mau.fi/mautrix-signal/pkg/signalmeow/types"
	"google.golang.org/protobuf/proto"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// TestHandleEvent_GroupMessage_NonMemberDropped checks that a message
// from someone the group's current member list does not include is
// dropped: nobody removed from a group, or who merely saw its invite
// link, can still post in it.
func TestHandleEvent_GroupMessage_NonMemberDropped(t *testing.T) {
	t.Parallel()

	member := uuid.New()
	outsider := uuid.New()
	dev := newFakeDevice(uuid.New())
	dev.groupTitle = "Book Club"
	dev.groupMembers = []signalmeow.GroupMember{{ACI: member}}
	c, sink := connectedTestConnector(dev)

	info := events.MessageInfo{Sender: outsider, ChatID: groupChatID}
	msg := &signalpb.DataMessage{Body: proto.String("hi all"), Timestamp: proto.Uint64(1)}
	c.handleEvent(t.Context(), sink, &events.ChatEvent{Info: info, Event: msg})

	if live := sink.LiveMessages()[groupChatID]; len(live) != 0 {
		t.Errorf("live = %+v, want a non-member's message dropped", live)
	}
}

// TestHandleEvent_GroupMessage_MemberKept checks that a current
// member's message is still reported.
func TestHandleEvent_GroupMessage_MemberKept(t *testing.T) {
	t.Parallel()

	member := uuid.New()
	dev := newFakeDevice(uuid.New())
	dev.groupTitle = "Book Club"
	dev.groupMembers = []signalmeow.GroupMember{{ACI: member}}
	c, sink := connectedTestConnector(dev)

	info := events.MessageInfo{Sender: member, ChatID: groupChatID}
	msg := &signalpb.DataMessage{Body: proto.String("hi all"), Timestamp: proto.Uint64(1)}
	c.handleEvent(t.Context(), sink, &events.ChatEvent{Info: info, Event: msg})

	if live := sink.LiveMessages()[groupChatID]; len(live) != 1 {
		t.Errorf("live = %+v, want the member's message kept", live)
	}
}

// TestHandleEvent_GroupReaction_NonMemberDropped checks that a
// reaction from a non-member is dropped the same way a message is.
func TestHandleEvent_GroupReaction_NonMemberDropped(t *testing.T) {
	t.Parallel()

	member := uuid.New()
	outsider := uuid.New()
	dev := newFakeDevice(uuid.New())
	dev.groupMembers = []signalmeow.GroupMember{{ACI: member}}
	c, sink := connectedTestConnector(dev)

	info := events.MessageInfo{Sender: outsider, ChatID: groupChatID}
	reaction := &signalpb.DataMessage_Reaction{
		Emoji: proto.String("👍"), TargetAuthorAci: proto.String(member.String()), TargetSentTimestamp: proto.Uint64(1),
	}
	c.handleEvent(t.Context(), sink, &events.ChatEvent{Info: info, Event: &signalpb.DataMessage{Reaction: reaction}})

	if sink.Has("reacted " + groupChatID + " " + messageRemoteID(member, 1) + " 1") {
		t.Error("a non-member's reaction must not be reported")
	}
}

// TestHandleEvent_GroupEdit_NonMemberDropped checks that an edit from
// a non-member is dropped.
func TestHandleEvent_GroupEdit_NonMemberDropped(t *testing.T) {
	t.Parallel()

	member := uuid.New()
	outsider := uuid.New()
	dev := newFakeDevice(uuid.New())
	dev.groupMembers = []signalmeow.GroupMember{{ACI: member}}
	c, sink := connectedTestConnector(dev)

	info := events.MessageInfo{Sender: outsider, ChatID: groupChatID}
	edit := &signalpb.EditMessage{
		TargetSentTimestamp: proto.Uint64(1),
		DataMessage:         &signalpb.DataMessage{Body: proto.String("edited"), Timestamp: proto.Uint64(2)},
	}
	c.handleEvent(t.Context(), sink, &events.ChatEvent{Info: info, Event: edit})

	if sink.Has("edited " + groupChatID + " " + messageRemoteID(outsider, 1)) {
		t.Error("a non-member's edit must not be reported")
	}
}

// TestHandleEvent_GroupTyping_NonMemberDropped checks that a typing
// indicator from a non-member is dropped the same way a message is:
// handleTyping used to skip the membership and block checks entirely.
func TestHandleEvent_GroupTyping_NonMemberDropped(t *testing.T) {
	t.Parallel()

	member := uuid.New()
	outsider := uuid.New()
	dev := newFakeDevice(uuid.New())
	dev.groupMembers = []signalmeow.GroupMember{{ACI: member}}
	c, sink := connectedTestConnector(dev)

	info := events.MessageInfo{Sender: outsider, ChatID: groupChatID}
	typing := &signalpb.TypingMessage{Action: signalpb.TypingMessage_STARTED.Enum()}
	c.handleEvent(t.Context(), sink, &events.ChatEvent{Info: info, Event: typing})

	if sink.Has("typing " + groupChatID + " true") {
		t.Error("a non-member's typing indicator must not be reported")
	}
}

// TestHandleEvent_GroupMessage_BlockedMemberDropped checks that a
// current member's message is still dropped once that member is on
// this account's block list.
func TestHandleEvent_GroupMessage_BlockedMemberDropped(t *testing.T) {
	t.Parallel()

	member := uuid.New()
	dev := newFakeDevice(uuid.New())
	dev.groupTitle = "Book Club"
	dev.groupMembers = []signalmeow.GroupMember{{ACI: member}}
	dev.blocked = map[uuid.UUID]bool{member: true}
	c, sink := connectedTestConnector(dev)

	info := events.MessageInfo{Sender: member, ChatID: groupChatID}
	msg := &signalpb.DataMessage{Body: proto.String("hi all"), Timestamp: proto.Uint64(1)}
	c.handleEvent(t.Context(), sink, &events.ChatEvent{Info: info, Event: msg})

	if live := sink.LiveMessages()[groupChatID]; len(live) != 0 {
		t.Errorf("live = %+v, want a blocked member's message dropped", live)
	}
}

// TestHandleEvent_GroupMessage_OwnSyncedMessageAlwaysAllowed checks
// that a message synced from the user's own other device is never
// checked against the member list: it already carries the account's
// own authority.
func TestHandleEvent_GroupMessage_OwnSyncedMessageAlwaysAllowed(t *testing.T) {
	t.Parallel()

	self := uuid.New()
	dev := newFakeDevice(self)
	dev.groupTitle = "Book Club"
	dev.groupMembers = nil // self is not even a listed member here
	c, sink := connectedTestConnector(dev)

	info := events.MessageInfo{Sender: self, ChatID: groupChatID}
	msg := &signalpb.DataMessage{Body: proto.String("hi all"), Timestamp: proto.Uint64(1)}
	c.handleEvent(t.Context(), sink, &events.ChatEvent{Info: info, Event: msg})

	if history := sink.Messages()[groupChatID]; len(history) != 1 {
		t.Errorf("history = %+v, want the self-synced message kept", history)
	}
}

// TestGroupMembership_RefreshesOnRevisionChange checks that a claimed
// group revision newer than the cached one triggers a real refetch,
// past groupFetchMinInterval, so a membership change (someone removed
// or added) is picked up rather than served from a stale cache.
func TestGroupMembership_RefreshesOnRevisionChange(t *testing.T) {
	t.Parallel()

	oldMember := uuid.New()
	newMember := uuid.New()
	dev := newFakeDevice(uuid.New())
	dev.groupTitle = "Book Club"
	dev.groupMembers = []signalmeow.GroupMember{{ACI: oldMember}}
	dev.groupRevision = 1
	c, _ := connectedTestConnector(dev)

	gid := types.GroupIdentifier(groupChatID)
	if _, ok := c.groupMembership(t.Context(), gid, 1); !ok {
		t.Fatal("groupMembership() first fetch failed")
	}
	if dev.groupInfoCalls != 1 {
		t.Fatalf("groupInfoCalls = %d, want 1 after the first fetch", dev.groupInfoCalls)
	}

	// Simulate the membership moving on between fetches, skipping past
	// the minimum interval a repeated claim would otherwise be rate
	// limited by.
	c.groups.mu.Lock()
	c.groups.snapshots[string(gid)].fetchedAt = time.Now().Add(-groupFetchMinInterval - time.Second)
	c.groups.mu.Unlock()

	dev.groupMembers = []signalmeow.GroupMember{{ACI: newMember}}
	dev.groupRevision = 2

	snap, ok := c.groupMembership(t.Context(), gid, 2)
	if !ok {
		t.Fatal("groupMembership() refresh failed")
	}
	if dev.groupInfoCalls != 2 {
		t.Errorf("groupInfoCalls = %d, want a second fetch once the revision claim is newer", dev.groupInfoCalls)
	}
	if snap.members[oldMember] || !snap.members[newMember] {
		t.Errorf("members = %+v, want only the new member after the refresh", snap.members)
	}
}

// TestGroupState_RecordFailure_EvictsTheOldestOnceBoundIsReached checks
// that the failed-group cache stays bounded, the same way reaction
// tracking does, rather than growing without limit for a stream of
// distinct unknown group keys.
func TestGroupState_RecordFailure_EvictsTheOldestOnceBoundIsReached(t *testing.T) {
	t.Parallel()

	var g groupState
	for range maxTrackedGroupFailures + 1 {
		g.recordFailure(uuid.New().String())
	}

	g.mu.Lock()
	tracked := len(g.failedAt)
	g.mu.Unlock()

	if tracked != maxTrackedGroupFailures {
		t.Errorf("tracked failures = %d, want %d", tracked, maxTrackedGroupFailures)
	}
}

// TestSenderBlocked_NotConnectedReportsNotBlocked checks that a lookup
// with nothing connected fails open rather than panicking, matching
// the same fail-open behaviour a lookup error gets.
func TestSenderBlocked_NotConnectedReportsNotBlocked(t *testing.T) {
	t.Parallel()

	c := &Connector{account: domain.Account{ID: "acc1"}}
	if c.senderBlocked(t.Context(), uuid.New()) {
		t.Error("senderBlocked() = true with nothing connected, want false")
	}
}

// TestSenderBlocked_LookupErrorReportsNotBlocked checks that a device
// error checking the block list is treated as not blocked, the same
// courtesy-filter fallback signalmeow itself uses for a direct chat.
func TestSenderBlocked_LookupErrorReportsNotBlocked(t *testing.T) {
	t.Parallel()

	dev := newFakeDevice(uuid.New())
	dev.isBlockedErr = errors.New("lookup failed")
	c, _ := connectedTestConnector(dev)

	if c.senderBlocked(t.Context(), uuid.New()) {
		t.Error("senderBlocked() = true on a lookup error, want false")
	}
}
