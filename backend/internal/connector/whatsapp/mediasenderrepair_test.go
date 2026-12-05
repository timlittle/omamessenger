package whatsapp

// mediasenderrepair_test.go covers the pass over message_keys that
// asks the sink to clear media an older release merged into another
// sender's message under a reused id (see docs/decisions.md), and its
// retry of a row the sink could not yet decide on.

import (
	"slices"
	"testing"
	"time"

	"go.mau.fi/whatsmeow/types"

	"github.com/timlittle/omamessenger/backend/internal/connector/connectortest"
	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// TestRepairMediaSenders_CallsTheSinkForEverySavedKey confirms the
// pass walks every message_keys row, including across more than one
// batch, passing each one's resolved sender identity: a lone, unmapped
// sender id marked ambiguous, and an outgoing key resolved to "self".
func TestRepairMediaSenders_CallsTheSinkForEverySavedKey(t *testing.T) {
	t.Parallel()

	_, sink, c, media := connectedMediaFixture(t)
	seedMessageKey(t, media, "chat", "r1", messageKey{senderID: "15551111111@s.whatsapp.net"})
	seedMessageKey(t, media, "chat", "r2", messageKey{fromMe: true})

	c.repairMediaSenders(t.Context())

	if !sink.Has("clearmedia chat r1 15551111111@s.whatsapp.net true") {
		t.Errorf("events = %q, want r1 called as ambiguous (no known mapping)", sink.Lines())
	}
	if !sink.Has("clearmedia chat r2 self false") {
		t.Errorf("events = %q, want r2's outgoing key resolved to \"self\"", sink.Lines())
	}
}

// TestRepairMediaSenders_PassesBothFormsWhenTheMappingIsKnown confirms
// a message_keys row saved under a LID that whatsmeow's own LID store
// already maps to a phone JID offers both forms to the sink, as not
// ambiguous: the two are confirmed to be the same genuine sender (see
// docs/decisions.md).
func TestRepairMediaSenders_PassesBothFormsWhenTheMappingIsKnown(t *testing.T) {
	t.Parallel()

	phone := types.NewJID("15552222222", types.DefaultUserServer)
	lid := types.NewJID("222222", types.HiddenUserServer)

	dev, sink, c, media := connectedMediaFixture(t)
	dev.lidPhones = map[string]types.JID{lid.String(): phone}
	seedMessageKey(t, media, "chat", "r1", messageKey{senderID: remoteID(lid)})

	c.repairMediaSenders(t.Context())

	want := "clearmedia chat r1 " + remoteID(lid) + "," + remoteID(phone) + " false"
	if !sink.Has(want) {
		t.Errorf("events = %q, want %q", sink.Lines(), want)
	}
}

// TestRepairMediaSenders_FlagsAnUnmappedFormAsAmbiguous confirms a
// message_keys row saved under a LID whatsmeow's LID store cannot map
// to anything is offered to the sink marked ambiguous, so the app
// never clears a message on the strength of that one form alone (see
// docs/decisions.md and connector.MediaSenderRepairer's own doc
// comment).
func TestRepairMediaSenders_FlagsAnUnmappedFormAsAmbiguous(t *testing.T) {
	t.Parallel()

	lid := types.NewJID("333333", types.HiddenUserServer)

	_, sink, c, media := connectedMediaFixture(t)
	seedMessageKey(t, media, "chat", "r1", messageKey{senderID: remoteID(lid)})

	c.repairMediaSenders(t.Context())

	want := "clearmedia chat r1 " + remoteID(lid) + " true"
	if !sink.Has(want) {
		t.Errorf("events = %q, want %q", sink.Lines(), want)
	}
	if slices.Contains(sink.ClearedMedia(), "chat/r1") {
		t.Error("an ambiguous, unmapped form must never be trusted to clear anything")
	}
}

// TestRepairMediaSenders_RunsOnlyOnce confirms a second pass, as a
// restart or reconnect would run, does nothing once the first one has
// recorded that it finished. Both rows map a phone JID this account's
// stored message plausibly used to the LID message_keys actually
// saved, so the first pass genuinely clears each one, not just calls
// the sink.
func TestRepairMediaSenders_RunsOnlyOnce(t *testing.T) {
	t.Parallel()

	phone1, lid1 := types.NewJID("15554444444", types.DefaultUserServer), types.NewJID("444444", types.HiddenUserServer)
	phone2, lid2 := types.NewJID("15555555555", types.DefaultUserServer), types.NewJID("555555", types.HiddenUserServer)

	dev, sink, c, media := connectedMediaFixture(t)
	dev.lidPhones = map[string]types.JID{lid1.String(): phone1}
	seedMessageKey(t, media, "chat", "r1", messageKey{senderID: remoteID(lid1)})

	c.repairMediaSenders(t.Context())
	if got := len(sink.ClearedMedia()); got != 1 {
		t.Fatalf("after the first pass, ClearedMedia = %d calls, want 1", got)
	}

	// A later message key, saved after the first pass finished, is
	// never swept up by a second pass: the repair is one-time, not an
	// ongoing watch.
	dev.lidPhones[lid2.String()] = phone2
	seedMessageKey(t, media, "chat", "r2", messageKey{senderID: remoteID(lid2)})
	c.repairMediaSenders(t.Context())

	if got := len(sink.ClearedMedia()); got != 1 {
		t.Errorf("after the second pass, ClearedMedia = %d calls, want still 1", got)
	}
}

// TestRepairMediaSenders_DoesNothingWithoutAMediaStore confirms a
// connector run without a media store, such as a test connector built
// with none, is simply skipped rather than failing.
func TestRepairMediaSenders_DoesNothingWithoutAMediaStore(t *testing.T) {
	t.Parallel()

	_, sink, c := connectedFixture(t)

	c.repairMediaSenders(t.Context())

	if got := len(sink.ClearedMedia()); got != 0 {
		t.Errorf("ClearedMedia = %d calls, want 0", got)
	}
}

// TestRepairMediaSenders_DoesNothingWithoutASession confirms a
// connector with a media store but no active session, such as one
// disconnected between runs, is skipped rather than failing: there is
// no device to check an ambiguous row's mapping against.
func TestRepairMediaSenders_DoesNothingWithoutASession(t *testing.T) {
	t.Parallel()

	media := newTestMediaStore(t)
	c := &Connector{account: domain.Account{ID: "wa-1"}, media: media}
	seedMessageKey(t, media, "chat", "r1", messageKey{senderID: "15551111111@s.whatsapp.net"})

	c.repairMediaSenders(t.Context())

	if done, err := media.mediaSenderRepairDone(t.Context()); err != nil || done {
		t.Errorf("mediaSenderRepairDone = %t, %v, want false: nothing ran without a session", done, err)
	}
}

// TestClearGivenUpMedia_ClearsEveryStillAmbiguousRow confirms the
// force-clear finishMediaSenderRepairPass runs once it gives up on a
// row reaches the sink for every location named, not just the first.
func TestClearGivenUpMedia_ClearsEveryStillAmbiguousRow(t *testing.T) {
	t.Parallel()

	sink := &connectortest.Sink{}
	ambiguous := []messageLocation{
		{conversationRemoteID: "chat-1", messageRemoteID: "r1"},
		{conversationRemoteID: "chat-2", messageRemoteID: "r2"},
	}

	clearGivenUpMedia(t.Context(), sink, "wa-1", ambiguous)

	got := sink.ClearedMedia()
	if len(got) != 2 || !slices.Contains(got, "chat-1/r1") || !slices.Contains(got, "chat-2/r2") {
		t.Errorf("ClearedMedia = %v, want both given-up rows cleared", got)
	}
}

// TestSenderKind reports a sender id's own JID server, or "" for one
// that is not a JID at all, such as "self", the fallback cand.senderIdentity
// can be given a Kind for.
func TestSenderKind(t *testing.T) {
	t.Parallel()

	lid := types.NewJID("999999", types.HiddenUserServer)
	phone := types.NewJID("15551234567", types.DefaultUserServer)

	tests := map[string]struct {
		senderID string
		want     string
	}{
		"a LID reports its own server":   {senderID: remoteID(lid), want: types.HiddenUserServer},
		"a phone JID reports its server": {senderID: remoteID(phone), want: types.DefaultUserServer},
		"self is not a JID at all":       {senderID: "self", want: ""},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if got := senderKind(tt.senderID); got != tt.want {
				t.Errorf("senderKind(%q) = %q, want %q", tt.senderID, got, tt.want)
			}
		})
	}
}

// TestRepairSenderMatch_SetsKindForAnAmbiguousID confirms an unmapped
// sender id is offered with its own JID server as Kind, so the app can
// still settle a plain mismatch within the same address kind without
// any mapping at all (see connector.SenderMatch's own doc comment).
func TestRepairSenderMatch_SetsKindForAnAmbiguousID(t *testing.T) {
	t.Parallel()

	dev := newFakeDevice()
	lid := types.NewJID("999999", types.HiddenUserServer)

	got := repairSenderMatch(t.Context(), dev, repairCandidate{senderIdentity: remoteID(lid)})

	if !got.Ambiguous || got.Kind != "lid" {
		t.Errorf("repairSenderMatch = %+v, want ambiguous with Kind \"lid\"", got)
	}
}

// TestRepairMediaSenders_RetriesAnAmbiguousRowRatherThanFinishing
// confirms a pass left with a row the sink could not yet decide on
// does not mark itself done: a mapping found later might still settle
// it, so a restart must not skip looking again.
func TestRepairMediaSenders_RetriesAnAmbiguousRowRatherThanFinishing(t *testing.T) {
	t.Parallel()

	lid := types.NewJID("666666", types.HiddenUserServer)

	_, sink, c, media := connectedMediaFixture(t)
	seedMessageKey(t, media, "chat", "r1", messageKey{senderID: remoteID(lid)})

	c.repairMediaSenders(t.Context())

	if done, err := media.mediaSenderRepairDone(t.Context()); err != nil || done {
		t.Fatalf("mediaSenderRepairDone = %t, %v; want false while a row stays ambiguous", done, err)
	}
	if got := len(sink.ClearedMedia()); got != 0 {
		t.Errorf("ClearedMedia = %d calls, want 0", got)
	}
}

// TestRepairMediaSenders_FinishesOnceTheSinkResolvesTheMapping
// confirms a row the sink could not decide on a first pass is cleared,
// and the pass marks itself done, once a later connect's own mapping
// (simulated here through Sink.ResolveAmbiguity) settles it.
func TestRepairMediaSenders_FinishesOnceTheSinkResolvesTheMapping(t *testing.T) {
	t.Parallel()

	lid := types.NewJID("777777", types.HiddenUserServer)

	_, sink, c, media := connectedMediaFixture(t)
	seedMessageKey(t, media, "chat", "r1", messageKey{senderID: remoteID(lid)})

	c.repairMediaSenders(t.Context())
	if done, _ := media.mediaSenderRepairDone(t.Context()); done {
		t.Fatalf("mediaSenderRepairDone = true after the first pass, want false")
	}

	sink.ResolveAmbiguity("r1")
	c.repairMediaSenders(t.Context())

	if done, err := media.mediaSenderRepairDone(t.Context()); err != nil || !done {
		t.Fatalf("mediaSenderRepairDone = %t, %v; want true once nothing is ambiguous", done, err)
	}
	if want := []string{"chat/r1"}; !slices.Equal(sink.ClearedMedia(), want) {
		t.Errorf("ClearedMedia = %q, want %q", sink.ClearedMedia(), want)
	}
}

// TestRepairMediaSenders_GivesUpAfterTheAttemptCap confirms a row that
// stays ambiguous forever - the mapping it would need is simply never
// coming - does not scan message_keys on every connect forever: once
// mediaSenderRepairMaxAttempts is reached, the pass marks itself done
// anyway, clearing that one row's media rather than keep serving it
// from a connector that will never decide it (see
// connector.MediaSenderRepairer's own doc comment).
func TestRepairMediaSenders_GivesUpAfterTheAttemptCap(t *testing.T) {
	t.Parallel()

	lid := types.NewJID("888888", types.HiddenUserServer)

	_, sink, c, media := connectedMediaFixture(t)
	seedMessageKey(t, media, "chat", "r1", messageKey{senderID: remoteID(lid)})

	for range mediaSenderRepairMaxAttempts - 1 {
		c.repairMediaSenders(t.Context())
		if done, _ := media.mediaSenderRepairDone(t.Context()); done {
			t.Fatalf("mediaSenderRepairDone = true before the attempt cap was reached")
		}
	}

	c.repairMediaSenders(t.Context())

	if done, err := media.mediaSenderRepairDone(t.Context()); err != nil || !done {
		t.Fatalf("mediaSenderRepairDone = %t, %v; want true once the attempt cap is reached", done, err)
	}
	if want := []string{"chat/r1"}; !slices.Equal(sink.ClearedMedia(), want) {
		t.Errorf("ClearedMedia = %q, want %q: the row was given up on, so its media is cleared", sink.ClearedMedia(), want)
	}
}

// TestRepairMediaSenders_GivesUpAfterTheAgeCap confirms the same give-up
// behaviour when enough time, rather than enough attempts, has passed
// since the first one: a connector that reconnects far less often
// than mediaSenderRepairMaxAttempts expects must still stop retrying,
// and clear the row's media, eventually.
func TestRepairMediaSenders_GivesUpAfterTheAgeCap(t *testing.T) {
	t.Parallel()

	lid := types.NewJID("999991", types.HiddenUserServer)

	_, sink, c, media := connectedMediaFixture(t)
	seedMessageKey(t, media, "chat", "r1", messageKey{senderID: remoteID(lid)})

	longAgo := time.Now().Add(-mediaSenderRepairMaxAge - time.Hour).Unix()
	if _, _, err := media.recordMediaSenderRepairAttempt(t.Context(), longAgo); err != nil {
		t.Fatal(err)
	}

	c.repairMediaSenders(t.Context())

	if done, err := media.mediaSenderRepairDone(t.Context()); err != nil || !done {
		t.Fatalf("mediaSenderRepairDone = %t, %v; want true once the first attempt is old enough", done, err)
	}
	if want := []string{"chat/r1"}; !slices.Equal(sink.ClearedMedia(), want) {
		t.Errorf("ClearedMedia = %q, want %q: the row was given up on, so its media is cleared", sink.ClearedMedia(), want)
	}
}
