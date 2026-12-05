package app_test

// coalescefairness_test.go covers the fairness and ordering guarantees
// messageUpdates and messageQueue must hold to even while sharing one
// byte budget (see coalesce.go), split out of coalesce_test.go to stay
// under its own file-length limit.

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/timlittle/omamessenger/backend/internal/app"
	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// TestIncoming_AddedAlwaysPublishesBeforeItsOwnUpdateUnderBudget
// confirms the ordering the security finding called out: a message
// whose own added event is still queued on the shared budget, and is
// then reacted to before that budget frees up, must still publish its
// added event before its own updated once both finally drain - an
// update can never overtake the add it belongs to.
func TestIncoming_AddedAlwaysPublishesBeforeItsOwnUpdateUnderBudget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t, false)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		go f.ingest.Run(ctx)
		synctest.Wait()

		const messageCount = 6 // several large messages, enough to exhaust the starting burst
		chats := make([]domain.Conversation, messageCount)
		remoteIDs := make([]string, messageCount)
		for i := range chats {
			remoteIDs[i] = fmt.Sprintf("m%d", i)
			chats[i] = f.conversation(t, fmt.Sprintf("chat%d", i), "Alex", domain.KindDirect)
			f.ingest.Incoming(ctx, "wa", chats[i].RemoteID, incoming(remoteIDs[i], bigIncomingText))
			time.Sleep(time.Millisecond) // deterministic flush order, as budgetBurstMessages uses
		}

		// The last message's own added event is still queued on the
		// budget (strictly increasing deadlines put it last): react
		// to it now, before the budget frees up, so its update has to
		// queue too.
		last := messageCount - 1
		isLast := func(d any) bool { msg, ok := d.(domain.Message); return ok && msg.RemoteID == remoteIDs[last] }

		f.ingest.Reacted(ctx, "wa", chats[last].RemoteID, remoteIDs[last], []domain.Reaction{{Emoji: "👍", Count: 1}})

		time.Sleep(10 * time.Minute) // comfortably enough for the budget to drain everything
		synctest.Wait()

		addedAt := indexOf(f.published, app.EventMessageAdded, isLast)
		updatedAt := indexOf(f.published, app.EventMessageUpdated, isLast)
		if addedAt < 0 || updatedAt < 0 {
			t.Fatalf("added at %d, updated at %d for %s, want both published", addedAt, updatedAt, remoteIDs[last])
		}
		if addedAt >= updatedAt {
			t.Errorf("message.added at %d, message.updated at %d for %s: want added strictly before its own update", addedAt, updatedAt, remoteIDs[last])
		}
	})
}

// TestReacted_PublishesAtLeastOnceASecondUnderContinuousReactions
// reproduces the security finding directly: coalesceWindow alone
// restarts on every reset, so a sender reacting faster than every
// window could keep a message's update from ever publishing. maxWait
// forces a flush attempt at least once a second regardless.
func TestReacted_PublishesAtLeastOnceASecondUnderContinuousReactions(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, ctx := freshFixture(t)
		chat := f.conversation(t, "chat", "Alex", domain.KindDirect)
		f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming("m1", "hi"))
		f.published.take()

		const rounds = 45 // 4.5s of reactions, each well inside coalesceWindow
		for i := range rounds {
			f.ingest.Reacted(ctx, "wa", chat.RemoteID, "m1", []domain.Reaction{{Emoji: "👍", Count: i + 1}})
			time.Sleep(100 * time.Millisecond)
		}
		synctest.Wait()

		got := takeDataOf(f.published, app.EventMessageUpdated)
		if len(got) < 3 {
			t.Fatalf("message.updated events over %d continuous reactions = %d, want at least a few: maxWait should have forced a flush roughly once a second", rounds, len(got))
		}
	})
}

// TestReacted_DoesNotStarveUnderASaturatingAddedStream reproduces the
// other half of the security finding: messageQueue draining first on
// every tick, with no bound, could let a sustained stream of added
// events claim the entire shared budget forever, so a reaction on an
// already-added, unrelated message never gets its turn. Alternating
// which one drains first each tick (see Ingest.runEventBudget) bounds
// the wait instead.
func TestReacted_DoesNotStarveUnderASaturatingAddedStream(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t, false)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		go f.ingest.Run(ctx)
		synctest.Wait()

		stable := f.conversation(t, "stable", "Alex", domain.KindDirect)
		f.ingest.Incoming(ctx, "wa", stable.RemoteID, incoming("stable-1", "hi"))
		flood := f.conversation(t, "flood", "Robin", domain.KindDirect)
		f.published.take()

		// A backlog well over the shared budget's starting burst, each
		// item costing almost one tick's own refill, so it takes many
		// seconds to clear - plenty of time for messageQueue to claim
		// every tick's refill for itself, as it did before this fix,
		// if nothing bounded it.
		floodText := strings.Repeat("a", 52200)
		const floodCount = 100
		for i := range floodCount {
			f.ingest.Incoming(ctx, "wa", flood.RemoteID, incoming(fmt.Sprintf("flood%d", i), floodText))
		}
		f.published.take()

		f.ingest.Reacted(ctx, "wa", stable.RemoteID, "stable-1", []domain.Reaction{{Emoji: "👍", Count: 1}})

		time.Sleep(time.Second) // past coalesceWindow, well before the backlog above finishes draining
		synctest.Wait()

		var found bool
		for _, d := range takeDataOf(f.published, app.EventMessageUpdated) {
			if msg, ok := d.(domain.Message); ok && msg.RemoteID == "stable-1" {
				found = true
			}
		}
		if !found {
			t.Fatal("message.updated for stable-1 never published within a second, despite the saturating added backlog, want a fair share of the budget")
		}
	})
}
