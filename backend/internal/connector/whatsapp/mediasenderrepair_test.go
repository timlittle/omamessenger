package whatsapp

// mediasenderrepair_test.go covers the one-time pass over message_keys
// that asks the sink to clear media an older release merged into
// another sender's message under a reused id (see docs/decisions.md).

import (
	"slices"
	"testing"

	"go.mau.fi/whatsmeow/types"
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
