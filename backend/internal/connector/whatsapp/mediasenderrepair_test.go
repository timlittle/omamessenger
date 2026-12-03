package whatsapp

// mediasenderrepair_test.go covers the one-time pass over message_keys
// that asks the sink to clear media an older release merged into
// another sender's message under a reused id (see docs/decisions.md).

import (
	"slices"
	"testing"
)

// TestRepairMediaSenders_CallsTheSinkForEverySavedKey confirms the
// pass walks every message_keys row, including across more than one
// batch, passing each one's resolved sender identity.
func TestRepairMediaSenders_CallsTheSinkForEverySavedKey(t *testing.T) {
	t.Parallel()

	_, sink, c, media := connectedMediaFixture(t)
	seedMessageKey(t, media, "chat", "r1", messageKey{senderID: "alice"})
	seedMessageKey(t, media, "chat", "r2", messageKey{fromMe: true})

	c.repairMediaSenders(t.Context())

	want := []string{"chat/r1", "chat/r2"}
	if got := sink.ClearedMedia(); len(got) != len(want) {
		t.Fatalf("ClearedMedia = %v, want %v", got, want)
	}
	for _, id := range want {
		if !slices.Contains(sink.ClearedMedia(), id) {
			t.Errorf("ClearedMedia() = %v, missing %q", sink.ClearedMedia(), id)
		}
	}

	if !sink.Has("clearmedia chat r2 self") {
		t.Error("the outgoing key's identity was not resolved to \"self\"")
	}
}

// TestRepairMediaSenders_RunsOnlyOnce confirms a second pass, as a
// restart or reconnect would run, does nothing once the first one has
// recorded that it finished.
func TestRepairMediaSenders_RunsOnlyOnce(t *testing.T) {
	t.Parallel()

	_, sink, c, media := connectedMediaFixture(t)
	seedMessageKey(t, media, "chat", "r1", messageKey{senderID: "alice"})

	c.repairMediaSenders(t.Context())
	if got := len(sink.ClearedMedia()); got != 1 {
		t.Fatalf("after the first pass, ClearedMedia = %d calls, want 1", got)
	}

	// A later message key, saved after the first pass finished, is
	// never swept up by a second pass: the repair is one-time, not an
	// ongoing watch.
	seedMessageKey(t, media, "chat", "r2", messageKey{senderID: "mallory"})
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
