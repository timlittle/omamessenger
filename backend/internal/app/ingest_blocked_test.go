// ingest_blocked_test.go covers Ingest.Blocked - a service's own report
// that a direct conversation's contact is blocked or unblocked, such as
// from another device - split out the same way ingest_organized_test.go
// is, to keep that file within the project's own line-length guideline.
package app_test

import (
	"slices"
	"testing"

	"github.com/timlittle/omamessenger/backend/internal/app"
	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// TestBlocked_UpdatesAndPublishesOnlyOnAChange confirms Blocked records
// a direct conversation's blocked state and publishes it, but only when
// it actually changes: a service re-sending its current state must not
// nag the UI with an event that changes nothing in it.
func TestBlocked_UpdatesAndPublishesOnlyOnAChange(t *testing.T) {
	t.Parallel()

	f := newFixture(t, false)
	ctx := t.Context()
	chat := f.conversation(t, "chat", "Chat", domain.KindDirect)

	f.ingest.Blocked(ctx, "wa", chat.RemoteID, false)
	if got := f.published.take(); len(got) != 0 {
		t.Errorf("events after reporting the already-stored state = %v, want none", got)
	}

	f.ingest.Blocked(ctx, "wa", chat.RemoteID, true)
	if got := f.published.take(); !slices.Equal(got, []string{app.EventConversationUpdated}) {
		t.Errorf("events after an actual change = %v, want one conversation.updated", got)
	}

	stored, err := f.store.Conversation(ctx, chat.ID)
	if err != nil || !stored.Blocked {
		t.Fatalf("Conversation after Blocked = %+v, %v; want Blocked true", stored, err)
	}

	// Reporting that same, now-current state again changes nothing
	// further.
	f.ingest.Blocked(ctx, "wa", chat.RemoteID, true)
	if got := f.published.take(); len(got) != 0 {
		t.Errorf("events after reporting the current state again = %v, want none", got)
	}
}

// TestBlocked_IgnoresAnUnknownConversation confirms a block report
// naming a conversation this account has never seen is silently
// ignored, the same as Organized does.
func TestBlocked_IgnoresAnUnknownConversation(t *testing.T) {
	t.Parallel()

	f := newFixture(t, false)
	ctx := t.Context()

	f.ingest.Blocked(ctx, "wa", "no-such-conversation", true)

	if got := f.published.take(); len(got) != 0 {
		t.Errorf("events for an unknown conversation = %v, want none", got)
	}
}

// TestBlocked_IgnoresAGroup confirms a block report for a group is
// dropped: blocking applies to a direct chat's one contact only (see
// Commands.BlockContact), and a service's block notice for a group
// names no particular member this could mean.
func TestBlocked_IgnoresAGroup(t *testing.T) {
	t.Parallel()

	f := newFixture(t, false)
	ctx := t.Context()
	group := f.conversation(t, "group", "Group", domain.KindGroup)

	f.ingest.Blocked(ctx, "wa", group.RemoteID, true)

	if got := f.published.take(); len(got) != 0 {
		t.Errorf("events for a group = %v, want none", got)
	}

	stored, err := f.store.Conversation(ctx, group.ID)
	if err != nil || stored.Blocked {
		t.Fatalf("Conversation after Blocked on a group = %+v, %v; want Blocked false", stored, err)
	}
}
