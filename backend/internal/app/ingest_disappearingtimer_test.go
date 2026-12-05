// ingest_disappearingtimer_test.go covers Ingest.DisappearingTimer,
// split into its own file rather than added to the already large
// ingest_test.go, to keep that file within the project's own
// line-length guideline (the same split ingest_organized_test.go
// already uses for Organized).
package app_test

import (
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/timlittle/omamessenger/backend/internal/app"
	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// TestDisappearingTimer_UpdatesAndPublishesOnlyOnAChange confirms
// DisappearingTimer records a chat's period and publishes it, but only
// when it actually changes: a connector re-reporting what is already
// stored must not nag the UI with nothing changed. The publish is
// coalesced per conversation id (see scheduleConversationUpdate), so
// the test runs inside synctest and waits out coalesceWindow before
// checking what was published.
func TestDisappearingTimer_UpdatesAndPublishesOnlyOnAChange(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, ctx := freshFixture(t)
		chat := f.conversation(t, "chat", "Chat", domain.KindDirect)

		f.ingest.DisappearingTimer(ctx, "wa", chat.RemoteID, 0)
		time.Sleep(time.Second) // past coalesceWindow
		synctest.Wait()
		if got := f.published.take(); len(got) != 0 {
			t.Errorf("events after reporting the already-stored period = %v, want none", got)
		}

		f.ingest.DisappearingTimer(ctx, "wa", chat.RemoteID, 86400)
		time.Sleep(time.Second)
		synctest.Wait()
		if got := f.published.take(); !slices.Equal(got, []string{app.EventConversationUpdated}) {
			t.Errorf("events after an actual change = %v, want one conversation.updated", got)
		}

		stored, err := f.store.Conversation(ctx, chat.ID)
		if err != nil || stored.DisappearingTimer != 86400 {
			t.Fatalf("Conversation after DisappearingTimer = %+v, %v; want 86400", stored, err)
		}

		f.ingest.DisappearingTimer(ctx, "wa", chat.RemoteID, 86400)
		time.Sleep(time.Second)
		synctest.Wait()
		if got := f.published.take(); len(got) != 0 {
			t.Errorf("events after reporting the current period again = %v, want none", got)
		}
	})
}

// TestDisappearingTimer_CoalescesAFloodOfAlternatingValues reproduces a
// sender toggling a valid disappearing period back and forth faster
// than any "did it change" gate alone can catch - the shell CPU finding
// this guards against - and confirms the coalescer (see
// scheduleConversationUpdate) still caps the publish rate: 1000
// alternating reports produce only a handful of conversation.updated
// events, and the conversation ends up holding, and having last
// published, the final value.
func TestDisappearingTimer_CoalescesAFloodOfAlternatingValues(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, ctx := freshFixture(t)
		chat := f.conversation(t, "chat", "Chat", domain.KindDirect)

		for i := range 1000 {
			seconds := int64(0)
			if i%2 == 0 {
				seconds = 86400
			}
			f.ingest.DisappearingTimer(ctx, "wa", chat.RemoteID, seconds)
		}

		time.Sleep(time.Second) // past coalesceWindow
		synctest.Wait()

		got := f.published.take()
		if len(got) > 5 {
			t.Errorf("events = %d, want at most a handful for 1000 alternating reports", len(got))
		}
		for _, event := range got {
			if event != app.EventConversationUpdated {
				t.Errorf("event = %q, want only conversation.updated", event)
			}
		}

		stored, err := f.store.Conversation(ctx, chat.ID)
		if err != nil || stored.DisappearingTimer != 0 {
			t.Fatalf("Conversation after the flood = %+v, %v; want the final value 0", stored, err)
		}
	})
}

// TestDisappearingTimer_IgnoresAnOutOfRangeValue confirms a report
// carrying a negative or absurdly large period, which a real service
// never sends, is dropped rather than stored, so a corrupt or hostile
// report can never leave a conversation's stored timer in a state no
// real client could produce.
func TestDisappearingTimer_IgnoresAnOutOfRangeValue(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	chat := f.conversation(t, "chat", "Chat", domain.KindDirect)

	f.ingest.DisappearingTimer(ctx, "wa", chat.RemoteID, -1)
	f.ingest.DisappearingTimer(ctx, "wa", chat.RemoteID, domain.MaxDisappearingTimerSeconds+1)

	if got := f.published.take(); len(got) != 0 {
		t.Errorf("events for an out-of-range period = %v, want none", got)
	}

	stored, err := f.store.Conversation(ctx, chat.ID)
	if err != nil || stored.DisappearingTimer != 0 {
		t.Fatalf("Conversation after an out-of-range report = %+v, %v; want unchanged at 0", stored, err)
	}
}

// TestDisappearingTimer_IgnoresAnUnknownConversation confirms a report
// naming a conversation this account has never seen is silently
// ignored, the same as Organized does.
func TestDisappearingTimer_IgnoresAnUnknownConversation(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)

	f.ingest.DisappearingTimer(ctx, "wa", "no-such-conversation", 86400)

	if got := f.published.take(); len(got) != 0 {
		t.Errorf("events for an unknown conversation = %v, want none", got)
	}
}
