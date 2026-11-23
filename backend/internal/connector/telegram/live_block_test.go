// live_block_test.go covers tg.UpdatePeerBlocked: a contact blocked or
// unblocked on another device or client, which previously never
// reached this connector at all - only our own SetBlocked ever set the
// stored flag.
package telegram

import (
	"slices"
	"testing"

	"github.com/gotd/td/tg"

	"github.com/timlittle/omamessenger/backend/internal/connector/connectortest"
	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// TestPeerBlocked_ReportsABlockAndUnblockForAKnownUser confirms a
// direct contact's block state change reaches connector.BlockReporter.
func TestPeerBlocked_ReportsABlockAndUnblockForAKnownUser(t *testing.T) {
	t.Parallel()

	var sink connectortest.Sink
	c := New(domain.Account{ID: "tg"}, "")
	c.learn("user:42:99")

	c.peerBlocked(t.Context(), &sink, &tg.UpdatePeerBlocked{Blocked: true, PeerID: &tg.PeerUser{UserID: 42}})
	c.peerBlocked(t.Context(), &sink, &tg.UpdatePeerBlocked{Blocked: false, PeerID: &tg.PeerUser{UserID: 42}})

	want := []string{"blocked user:42:99 true", "blocked user:42:99 false"}
	if got := sink.Lines(); !slices.Equal(got, want) {
		t.Errorf("events = %q, want %q", got, want)
	}
}

// TestPeerBlocked_IgnoresAnUnlearnedUser confirms a block report for a
// peer this connector has not resolved is dropped.
func TestPeerBlocked_IgnoresAnUnlearnedUser(t *testing.T) {
	t.Parallel()

	var sink connectortest.Sink
	c := New(domain.Account{ID: "tg"}, "")

	c.peerBlocked(t.Context(), &sink, &tg.UpdatePeerBlocked{Blocked: true, PeerID: &tg.PeerUser{UserID: 42}})

	if got := sink.Lines(); len(got) != 0 {
		t.Errorf("events = %q, want none", got)
	}
}

// TestPeerBlocked_IgnoresAGroupOrChannel confirms a block report naming
// a chat or channel, which blocking never applies to, is dropped
// rather than reported under a conversation the UI would misread.
func TestPeerBlocked_IgnoresAGroupOrChannel(t *testing.T) {
	t.Parallel()

	var sink connectortest.Sink
	c := New(domain.Account{ID: "tg"}, "")
	c.learn("chat:7")
	c.learn("channel:5:3")

	c.peerBlocked(t.Context(), &sink, &tg.UpdatePeerBlocked{Blocked: true, PeerID: &tg.PeerChat{ChatID: 7}})
	c.peerBlocked(t.Context(), &sink, &tg.UpdatePeerBlocked{Blocked: true, PeerID: &tg.PeerChannel{ChannelID: 5}})

	if got := sink.Lines(); len(got) != 0 {
		t.Errorf("events = %q, want none", got)
	}
}
