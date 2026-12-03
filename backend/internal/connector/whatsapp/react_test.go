package whatsapp

// React is driven through a fake device, the way send_test.go drives
// Send, since the fake is the only way to see the reaction message
// Connector asked whatsmeow to send without reaching WhatsApp's
// servers.

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"go.mau.fi/whatsmeow/types"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

func TestReact_SendsAndTalliesADirectReaction(t *testing.T) {
	t.Parallel()

	dev, sink, c, media := connectedMediaFixture(t)

	if err := media.putMessageKey(t.Context(), directChat.RemoteID, "M1", messageKey{senderID: remoteID(directPeer), fromMe: false, timestamp: 1000}); err != nil {
		t.Fatal(err)
	}

	if err := c.React(t.Context(), directChat, "M1", "👍"); err != nil {
		t.Fatal(err)
	}

	if len(dev.sent) != 1 {
		t.Fatalf("sent = %+v, want one reaction message", dev.sent)
	}

	r := dev.sent[0].msg.GetReactionMessage()
	if r.GetText() != "👍" || r.GetKey().GetID() != "M1" || r.GetKey().GetFromMe() {
		t.Errorf("reaction = %+v, want it to react to M1, not sent by us", r)
	}
	if r.GetKey().GetParticipant() != "" {
		t.Errorf("participant = %q, want none in a direct chat", r.GetKey().GetParticipant())
	}

	if !sink.Has("reacted " + directChat.RemoteID + " M1 1") {
		t.Errorf("events = %q, want one reaction chip reported", sink.Lines())
	}
}

func TestReact_SetsTheParticipantInAGroup(t *testing.T) {
	t.Parallel()

	dev, _, c, media := connectedMediaFixture(t)

	sender := types.NewJID("15557654321", types.DefaultUserServer)
	if err := media.putMessageKey(t.Context(), groupChat.RemoteID, "M2", messageKey{senderID: remoteID(sender), fromMe: false, timestamp: 1000}); err != nil {
		t.Fatal(err)
	}

	if err := c.React(t.Context(), groupChat, "M2", "❤️"); err != nil {
		t.Fatal(err)
	}

	r := dev.sent[0].msg.GetReactionMessage()
	if r.GetKey().GetParticipant() != remoteID(sender) {
		t.Errorf("participant = %q, want the group member who sent M2", r.GetKey().GetParticipant())
	}
}

func TestReact_ToOurOwnMessageSetsNoParticipant(t *testing.T) {
	t.Parallel()

	dev, _, c, media := connectedMediaFixture(t)

	if err := media.putMessageKey(t.Context(), groupChat.RemoteID, "M3", messageKey{senderID: "", fromMe: true, timestamp: 1000}); err != nil {
		t.Fatal(err)
	}

	if err := c.React(t.Context(), groupChat, "M3", "👍"); err != nil {
		t.Fatal(err)
	}

	r := dev.sent[0].msg.GetReactionMessage()
	if !r.GetKey().GetFromMe() || r.GetKey().GetParticipant() != "" {
		t.Errorf("key = %+v, want fromMe with no participant for our own message", r.GetKey())
	}
}

func TestReact_ClearingSendsAnEmptyReactionAndLowersTheTally(t *testing.T) {
	t.Parallel()

	dev, sink, c, media := connectedMediaFixture(t)

	if err := media.putMessageKey(t.Context(), directChat.RemoteID, "M1", messageKey{senderID: remoteID(directPeer), fromMe: false, timestamp: 1000}); err != nil {
		t.Fatal(err)
	}

	if err := c.React(t.Context(), directChat, "M1", "👍"); err != nil {
		t.Fatal(err)
	}
	if err := c.React(t.Context(), directChat, "M1", ""); err != nil {
		t.Fatal(err)
	}

	r := dev.sent[1].msg.GetReactionMessage()
	if r.GetText() != "" {
		t.Errorf("text = %q, want an empty reaction to clear it", r.GetText())
	}
	if !sink.Has("reacted " + directChat.RemoteID + " M1 0") {
		t.Errorf("events = %q, want the chip gone after clearing", sink.Lines())
	}
}

// TestReactAs_PrefersTheAppsSenderOverAPoisonedKey confirms a reaction
// targets the group member the app itself stored as M2's sender, not a
// stale cached one left behind by a reused message id (see
// docs/decisions.md): the attack React's own stale-key checks did not
// cover before this.
func TestReactAs_PrefersTheAppsSenderOverAPoisonedKey(t *testing.T) {
	t.Parallel()

	dev, _, c, media := connectedMediaFixture(t)

	mallory := types.NewJID("15557654321", types.DefaultUserServer)
	alice := types.NewJID("15551112222", types.DefaultUserServer)
	if err := media.putMessageKey(t.Context(), groupChat.RemoteID, "M2", messageKey{senderID: remoteID(mallory), fromMe: false, timestamp: 1000}); err != nil {
		t.Fatal(err)
	}

	if err := c.ReactAs(t.Context(), groupChat, "M2", remoteID(alice), "❤️"); err != nil {
		t.Fatal(err)
	}

	r := dev.sent[0].msg.GetReactionMessage()
	if r.GetKey().GetParticipant() != remoteID(alice) {
		t.Errorf("participant = %q, want the app's own sender %q, not the cached one", r.GetKey().GetParticipant(), remoteID(alice))
	}
}

// TestReactAs_PrefersTheAppsSenderOfSelfOverAPoisonedKey confirms the
// same preference for the app recording the message as one of this
// account's own, overriding a cached key that disagrees.
func TestReactAs_PrefersTheAppsSenderOfSelfOverAPoisonedKey(t *testing.T) {
	t.Parallel()

	dev, _, c, media := connectedMediaFixture(t)

	mallory := types.NewJID("15557654321", types.DefaultUserServer)
	if err := media.putMessageKey(t.Context(), groupChat.RemoteID, "M2", messageKey{senderID: remoteID(mallory), fromMe: false, timestamp: 1000}); err != nil {
		t.Fatal(err)
	}

	if err := c.ReactAs(t.Context(), groupChat, "M2", "self", "❤️"); err != nil {
		t.Fatal(err)
	}

	r := dev.sent[0].msg.GetReactionMessage()
	if !r.GetKey().GetFromMe() || r.GetKey().GetParticipant() != "" {
		t.Errorf("key = %+v, want fromMe with no participant, from the app's own record", r.GetKey())
	}
}

// TestReactAs_UsesTheCachedKeyWhenTheAppGivesNoSender confirms a
// connector asked through the plain Reactor interface, with nothing to
// check against, keeps working exactly as before.
func TestReactAs_UsesTheCachedKeyWhenTheAppGivesNoSender(t *testing.T) {
	t.Parallel()

	dev, _, c, media := connectedMediaFixture(t)

	sender := types.NewJID("15557654321", types.DefaultUserServer)
	if err := media.putMessageKey(t.Context(), groupChat.RemoteID, "M2", messageKey{senderID: remoteID(sender), fromMe: false, timestamp: 1000}); err != nil {
		t.Fatal(err)
	}

	if err := c.ReactAs(t.Context(), groupChat, "M2", "", "❤️"); err != nil {
		t.Fatal(err)
	}

	r := dev.sent[0].msg.GetReactionMessage()
	if r.GetKey().GetParticipant() != remoteID(sender) {
		t.Errorf("participant = %q, want the cached sender when the app gives none", r.GetKey().GetParticipant())
	}
}

func TestReact_UnknownTargetFailsSafely(t *testing.T) {
	t.Parallel()

	dev, _, c, _ := connectedMediaFixture(t)

	err := c.React(t.Context(), directChat, "never-seen", "👍")
	if !errors.Is(err, errUnknownReactionTarget) {
		t.Errorf("React = %v, want errUnknownReactionTarget", err)
	}
	if len(dev.sent) != 0 {
		t.Errorf("sent = %+v, want nothing sent for an unknown target", dev.sent)
	}
}

func TestReact_FailsWithoutAMediaStore(t *testing.T) {
	t.Parallel()

	_, _, c := connectedFixture(t)

	if err := c.React(t.Context(), directChat, "M1", "👍"); !errors.Is(err, errNotConnected) {
		t.Errorf("React = %v, want errNotConnected without a media store", err)
	}
}

func TestReact_WrapsAWhatsAppError(t *testing.T) {
	t.Parallel()

	dev, sink, c, media := connectedMediaFixture(t)
	dev.sendErr = errors.New("server unavailable")

	if err := media.putMessageKey(t.Context(), directChat.RemoteID, "M1", messageKey{senderID: remoteID(directPeer), fromMe: false, timestamp: 1000}); err != nil {
		t.Fatal(err)
	}

	if err := c.React(t.Context(), directChat, "M1", "👍"); !errors.Is(err, dev.sendErr) {
		t.Errorf("React = %v, want it to wrap the device's error", err)
	}
	if sink.Has("reacted " + directChat.RemoteID + " M1 1") {
		t.Error("a reaction was tallied despite the send failing")
	}
}

func TestReact_FailsForABadConversationID(t *testing.T) {
	t.Parallel()

	_, _, c, _ := connectedMediaFixture(t)

	err := c.React(t.Context(), domain.Conversation{RemoteID: "not-a-jid"}, "M1", "👍")
	if !errors.Is(err, errBadRemoteID) {
		t.Errorf("React = %v, want errBadRemoteID", err)
	}
}

func TestReactTo_AccumulatesPerSenderAndClears(t *testing.T) {
	t.Parallel()

	c := New(domain.Account{ID: "wa"}, t.TempDir())

	got := c.reactTo("conv", "msg", "nadia", "👍")
	want := []domain.Reaction{{Emoji: "👍", Count: 1, Mine: false}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("reactTo(nadia) = %+v, want %+v", got, want)
	}

	got = c.reactTo("conv", "msg", "self", "👍")
	want = []domain.Reaction{{Emoji: "👍", Count: 2, Mine: true}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("reactTo(self, same emoji) = %+v, want %+v", got, want)
	}

	got = c.reactTo("conv", "msg", "nadia", "")
	want = []domain.Reaction{{Emoji: "👍", Count: 1, Mine: true}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("reactTo(nadia, cleared) = %+v, want %+v", got, want)
	}
}

// TestReactTo_DropsAnOversizedEmoji confirms an implausibly long
// ReactionMessage.Text is treated the same as clearing the reaction,
// rather than stored and tallied verbatim: a sender can send arbitrary
// text as a "reaction", and nothing upstream of this connector's own
// cache would otherwise bound its length.
func TestReactTo_DropsAnOversizedEmoji(t *testing.T) {
	t.Parallel()

	c := New(domain.Account{ID: "wa"}, t.TempDir())

	huge := strings.Repeat("x", domain.MaxReactionEmojiLength+1)
	got := c.reactTo("conv", "msg", "nadia", huge)
	if len(got) != 0 {
		t.Errorf("reactTo(oversized emoji) = %+v, want no reaction tallied", got)
	}
}

// TestReactTo_DropsAnOversizedMessageRemoteID confirms a
// ReactionMessage.Key.ID past domain.MaxRemoteIDLength is never
// tracked in c.reactions: that id is read straight from the reacting
// sender's own message, with no length limit of its own before this
// runs, and a real message id this connector would ever recognise
// again is always far shorter (see normalize.go's remoteID and
// device.go's generateMessageID), so nothing legitimate is ever
// dropped, while a sender naming an implausibly long id, repeated for
// as many distinct "messages" as maxReactionTargets allows, could
// otherwise grow the cache's own keys without limit.
func TestReactTo_DropsAnOversizedMessageRemoteID(t *testing.T) {
	t.Parallel()

	c := New(domain.Account{ID: "wa"}, t.TempDir())

	huge := strings.Repeat("m", domain.MaxRemoteIDLength+1)
	got := c.reactTo("conv", huge, "nadia", "👍")
	if len(got) != 0 {
		t.Errorf("reactTo(oversized message id) = %+v, want no reaction tallied", got)
	}
	if _, tracked := c.reactions["conv/"+huge]; tracked {
		t.Error("an oversized message id was tracked in c.reactions")
	}
}

// TestReactTo_EvictsTheOldestMessageOnceFull confirms a sender naming
// an endless stream of message ids cannot grow c.reactions forever: once
// maxReactionTargets distinct messages are tracked, the oldest one's own
// tally is forgotten to make room for a new one.
func TestReactTo_EvictsTheOldestMessageOnceFull(t *testing.T) {
	t.Parallel()

	c := New(domain.Account{ID: "wa"}, t.TempDir())
	c.reactTo("conv", "first", "nadia", "👍")

	for i := 0; i < maxReactionTargets; i++ {
		c.reactTo("conv", "filler"+string(rune(i)), "nadia", "👍")
	}

	if len(c.reactions) > maxReactionTargets {
		t.Fatalf("tracked %d messages, want at most %d", len(c.reactions), maxReactionTargets)
	}
	if _, tracked := c.reactions["conv/first"]; tracked {
		t.Error("the oldest message was not evicted once the cache filled up")
	}
}

// TestReactTo_RefusesAReactorPastTheCap confirms a message already at
// maxReactorsPerMessage distinct reactors keeps every existing vote
// rather than letting one more displace it.
func TestReactTo_RefusesAReactorPastTheCap(t *testing.T) {
	t.Parallel()

	c := New(domain.Account{ID: "wa"}, t.TempDir())
	for i := 0; i < maxReactorsPerMessage; i++ {
		c.reactTo("conv", "msg", "reactor"+string(rune(i)), "👍")
	}

	got := c.reactTo("conv", "msg", "one-too-many", "👍")
	if len(got) != 1 || got[0].Count != maxReactorsPerMessage {
		t.Errorf("reactTo(past the reactor cap) count = %+v, want %d kept", got, maxReactorsPerMessage)
	}
}

// TestReactTo_ForgetsAMessageOnceItsTallyIsEmpty confirms clearing the
// only reaction a message had removes its entry from c.reactions
// outright, rather than leaving an empty map behind that a sender could
// otherwise pad the cache with by reacting then clearing repeatedly.
func TestReactTo_ForgetsAMessageOnceItsTallyIsEmpty(t *testing.T) {
	t.Parallel()

	c := New(domain.Account{ID: "wa"}, t.TempDir())
	c.reactTo("conv", "msg", "nadia", "👍")
	c.reactTo("conv", "msg", "nadia", "")

	if _, tracked := c.reactions["conv/msg"]; tracked {
		t.Error("an emptied message's tally was not forgotten")
	}
}
