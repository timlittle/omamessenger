// live_edit_test.go covers the live editMessage handler, split out of
// live_test.go to stay under its own length limit.
package telegram

import (
	"slices"
	"strings"
	"testing"

	"github.com/gotd/td/tg"

	"github.com/timlittle/omamessenger/backend/internal/connector/connectortest"
	"github.com/timlittle/omamessenger/backend/internal/domain"
)

func TestEditMessage_ReportsAnEditedMessageInAKnownConversation(t *testing.T) {
	t.Parallel()

	var sink connectortest.Sink
	c := New(domain.Account{ID: "tg"}, "")
	edit := &tg.Message{ID: 7, PeerID: &tg.PeerUser{UserID: 42}, Message: "fixed"}

	// Not in entities and never learned: dropped.
	c.editMessage(t.Context(), &sink, edit, tg.Entities{})
	if got := sink.Lines(); len(got) != 0 {
		t.Errorf("events = %q, want none for an unknown peer", got)
	}

	c.editMessage(t.Context(), &sink, edit, tg.Entities{Users: map[int64]*tg.User{42: nadia()}})
	want := []string{"edited user:42:99 7"}
	if got := sink.Lines(); !slices.Equal(got, want) {
		t.Errorf("events = %q, want %q", got, want)
	}

	sink = connectortest.Sink{}
	c.learn("user:42:99")
	c.editMessage(t.Context(), &sink, edit, tg.Entities{})
	if got := sink.Lines(); !slices.Equal(got, want) {
		t.Errorf("events = %q, want %q for a known peer", got, want)
	}
}

// TestEditMessage_ReportsAnEditHideUpdateAsAReactionNotAnEdit
// reproduces the security finding: Telegram sets EditHide, and shows
// the message as unmodified, for a reaction-only change to a private
// chat or basic group message, not for real content changes. Routing
// that through sink.Edited republished the whole message and wrongly
// marked it edited; it must go through sink.Reacted instead.
func TestEditMessage_ReportsAnEditHideUpdateAsAReactionNotAnEdit(t *testing.T) {
	t.Parallel()

	var sink connectortest.Sink
	c := New(domain.Account{ID: "tg"}, "")
	c.learn("user:42:99")

	edit := &tg.Message{
		ID: 7, PeerID: &tg.PeerUser{UserID: 42}, Message: "fixed", EditHide: true,
		Reactions: tg.MessageReactions{Results: []tg.ReactionCount{{Reaction: &tg.ReactionEmoji{Emoticon: "👍"}, Count: 1}}},
	}

	c.editMessage(t.Context(), &sink, edit, tg.Entities{})

	want := []string{"reacted user:42:99 7 1"}
	if got := sink.Lines(); !slices.Equal(got, want) {
		t.Errorf("events = %q, want %q", got, want)
	}
}

func TestEditMessage_IgnoresAnUpdateThatIsNotAMessage(t *testing.T) {
	t.Parallel()

	var sink connectortest.Sink
	c := New(domain.Account{ID: "tg"}, "")
	c.editMessage(t.Context(), &sink, &tg.MessageEmpty{ID: 9}, tg.Entities{})

	if got := sink.Lines(); len(got) != 0 {
		t.Errorf("events = %q, want none", got)
	}
}

// TestEditMessage_LogsWhenItsConversationIsNeverResolved confirms an
// edit for a conversation this connector never learned is dropped with
// a category line.
func TestEditMessage_LogsWhenItsConversationIsNeverResolved(t *testing.T) {
	buf := captureLog(t)

	var sink connectortest.Sink
	c := New(domain.Account{ID: "tg"}, "")
	c.editMessage(t.Context(), &sink, &tg.Message{ID: 7, PeerID: &tg.PeerUser{UserID: 42}, Message: "fixed"}, tg.Entities{})

	if got := buf.String(); !strings.Contains(got, "telegram: dropped message (reason=edit for an unresolved conversation)") {
		t.Errorf("log = %q, want a dropped-message line naming the reason", got)
	}
}

// TestEditMessage_UpgradesACachedPlaceholderWhenItsEntitiesResolve
// confirms an edit whose own entities resolve a peer this connector
// had only ever cached as a placeholder also reports the upgrade,
// the same as a brand-new message's own resolution does: an edit is
// just as able to be the first live update that actually carries the
// sender's entity.
func TestEditMessage_UpgradesACachedPlaceholderWhenItsEntitiesResolve(t *testing.T) {
	t.Parallel()

	sink := &recordingSink{Sink: &connectortest.Sink{}}
	c := New(domain.Account{ID: "tg"}, "")
	c.learn("user:42:0")

	edit := &tg.Message{ID: 7, PeerID: &tg.PeerUser{UserID: 42}, Message: "fixed"}
	c.editMessage(t.Context(), sink, edit, tg.Entities{Users: map[int64]*tg.User{42: nadia()}})

	want := []remoteIDChangeCall{{"tg", "user:42:0", "user:42:99"}}
	if !slices.Equal(sink.remoteIDs, want) {
		t.Errorf("remoteIDs = %+v, want %+v", sink.remoteIDs, want)
	}
}
