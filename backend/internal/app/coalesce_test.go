package app_test

// coalesce_test.go covers the message.updated and conversation.updated
// coalescing in coalesce.go: driven through Reacted, SenderName,
// Deleted, RemoveAccount and Run, since the coalescer and its own
// timers are unexported. It also covers messageQueue, the ordered
// byte budget message.added and message.removed share with it: driven
// through Incoming and Deleted.

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/timlittle/omamessenger/backend/internal/app"
	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// TestReacted_CoalescesABurstIntoOneEventWithTheLatestState
// reproduces the security finding directly: a reaction toggled many
// times in quick succession must produce at most one message.updated
// event, carrying the latest tally, rather than one per toggle.
func TestReacted_CoalescesABurstIntoOneEventWithTheLatestState(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, ctx := freshFixture(t)
		chat := f.conversation(t, "chat", "Alex", domain.KindDirect)
		f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming("e1", "hi"))
		f.published.take()

		for i := 1; i <= 5; i++ {
			f.ingest.Reacted(ctx, "wa", chat.RemoteID, "e1", []domain.Reaction{{Emoji: "👍", Count: i, Mine: true}})
			time.Sleep(50 * time.Millisecond) // well inside coalesceWindow
		}

		time.Sleep(time.Second)
		synctest.Wait()

		got, ok := f.published.lastOf(app.EventMessageUpdated).(domain.Message)
		if !ok {
			t.Fatal("no message.updated event was published for the burst")
		}
		if len(got.Reactions) != 1 || got.Reactions[0].Count != 5 {
			t.Errorf("published reactions = %+v, want the burst's latest count 5", got.Reactions)
		}

		if events := f.published.take(); !slices.Equal(events, []string{app.EventMessageUpdated}) {
			t.Errorf("events = %v, want exactly one %v for the whole burst", events, app.EventMessageUpdated)
		}
	})
}

// TestDeleted_CancelsAPendingCoalescedUpdateForTheSameMessage
// reproduces the ordering the security finding called out: a reaction
// still waiting out its coalesce window when the same message is
// deleted must never publish its own update afterwards and resurrect
// a message the UI was just told is gone.
func TestDeleted_CancelsAPendingCoalescedUpdateForTheSameMessage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, ctx := freshFixture(t)
		chat := f.conversation(t, "chat", "Alex", domain.KindDirect)
		f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming("d1", "first"))
		f.published.take()

		f.ingest.Reacted(ctx, "wa", chat.RemoteID, "d1", []domain.Reaction{{Emoji: "👍", Count: 1}})
		f.ingest.Deleted(ctx, "wa", []string{chat.RemoteID}, []string{"d1"})

		time.Sleep(time.Second)
		synctest.Wait()

		if got := f.published.take(); slices.Contains(got, app.EventMessageUpdated) {
			t.Errorf("events = %v, want no %s after the message was already removed", got, app.EventMessageUpdated)
		}
	})
}

// TestIngestRun_StopsAPendingCoalescedUpdateOnShutdown confirms a
// reaction still waiting out coalesceWindow when the helper's root
// context is cancelled never publishes afterwards: Run must stop that
// timer the same way it stops a pending read-receipt flush.
func TestIngestRun_StopsAPendingCoalescedUpdateOnShutdown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t, false)
		ctx, cancel := context.WithCancel(t.Context())
		chat := f.conversation(t, "chat", "Alex", domain.KindDirect)
		f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming("in-1", "hello"))
		f.published.take()

		runDone := make(chan struct{})
		go func() {
			f.ingest.Run(ctx)
			close(runDone)
		}()
		synctest.Wait()

		f.ingest.Reacted(ctx, "wa", chat.RemoteID, "in-1", []domain.Reaction{{Emoji: "👍", Count: 1}})
		cancel()
		synctest.Wait()

		select {
		case <-runDone:
		default:
			t.Fatal("Run did not return after the root context was cancelled")
		}

		time.Sleep(time.Second) // past coalesceWindow, had the timer not been stopped
		synctest.Wait()

		if got := f.published.take(); len(got) != 0 {
			t.Errorf("events = %v, want none: shutdown must stop a still-pending coalesced update", got)
		}
	})
}

// TestSenderName_CoalescesFanOutAcrossConversationsIntoOneEventEach
// reproduces the security finding's first cause directly: one
// sender's name change, reported several times in quick succession
// as whatsmeow's push name event itself can repeat, must publish at
// most one conversation.updated per conversation it touches, rather
// than one per SenderName call for every one of them.
func TestSenderName_CoalescesFanOutAcrossConversationsIntoOneEventEach(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, ctx := freshFixture(t)
		chats := []domain.Conversation{
			f.conversation(t, "chat1", "group one", domain.KindGroup),
			f.conversation(t, "chat2", "group two", domain.KindGroup),
			f.conversation(t, "chat3", "group three", domain.KindGroup),
		}
		for _, chat := range chats {
			f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming("m-"+chat.ID, "hi"))
		}
		f.published.take()

		for i := 1; i <= 5; i++ {
			f.ingest.SenderName(ctx, "wa", "alex", fmt.Sprintf("Alex %d", i))
			time.Sleep(50 * time.Millisecond) // well inside coalesceWindow
		}

		time.Sleep(time.Second)
		synctest.Wait()

		got := f.published.take()
		count := 0
		for _, name := range got {
			if name == app.EventConversationUpdated {
				count++
			}
		}
		if count != len(chats) {
			t.Errorf("conversation.updated events = %d, want %d: one per conversation the burst touched, not one per SenderName call", count, len(chats))
		}
	})
}

// TestSenderName_PendingConversationUpdateNeverOutlivesAccountRemoval
// checks the ordering the security finding called out: a
// conversation.updated still waiting out its coalesce window when the
// conversation's own account is removed must never publish afterwards
// and resurrect a conversation the UI was just told is gone.
func TestSenderName_PendingConversationUpdateNeverOutlivesAccountRemoval(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, ctx := freshFixture(t)
		chat := f.conversation(t, "chat", "group", domain.KindGroup)
		f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming("m1", "hi"))
		f.published.take()

		f.ingest.SenderName(ctx, "wa", "alex", "Alexander")
		if err := f.commands.RemoveAccount(ctx, "wa"); err != nil {
			t.Fatal(err)
		}

		if got := f.published.take(); !slices.Contains(got, app.EventAccountRemoved) {
			t.Fatalf("events = %v, want %s published for the removal", got, app.EventAccountRemoved)
		}

		time.Sleep(time.Second) // past coalesceWindow
		synctest.Wait()

		if got := f.published.take(); slices.Contains(got, app.EventConversationUpdated) {
			t.Errorf("events = %v, want no %s for a conversation whose account was removed before the pending update fired", got, app.EventConversationUpdated)
		}
	})
}

// bigIncomingText escapes to roughly 390 KB, under a single message's
// own cap but well over the 1 MiB/s shared budget once a few collide.
var bigIncomingText = strings.Repeat("<", domain.MaxIncomingTextLength)

// takeDataOf returns every event named name's own data, in publish
// order, and forgets everything published so far.
func takeDataOf(p *fakePublisher, name string) []any {
	p.mu.Lock()
	defer p.mu.Unlock()
	var data []any
	for i, n := range p.names {
		if n == name {
			data = append(data, p.data[i])
		}
	}
	p.names, p.data = nil, nil
	return data
}

// budgetBurstMessages stores messageCount large messages, one per
// conversation, and returns their conversations and remote ids.
func budgetBurstMessages(t *testing.T, f *fixture, messageCount int) ([]domain.Conversation, []string) {
	t.Helper()

	chats := make([]domain.Conversation, messageCount)
	remoteIDs := make([]string, messageCount)
	for i := range chats {
		remoteIDs[i] = fmt.Sprintf("m%d", i)
		chats[i] = f.conversation(t, fmt.Sprintf("chat%d", i), "Alex", domain.KindDirect)
		f.ingest.Incoming(t.Context(), "wa", chats[i].RemoteID, incoming(remoteIDs[i], bigIncomingText))
	}
	f.published.take()

	return chats, remoteIDs
}

// TestReacted_CapsTotalBytesPublishedPerSecondAcrossMessages
// reproduces the security finding: several large messages reacted to
// at once must not all publish the moment their debounce windows
// elapse, since together they outweigh the shared budget. The 1ms
// gap between each Reacted call gives deterministic flush order.
func TestReacted_CapsTotalBytesPublishedPerSecondAcrossMessages(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t, false)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		go f.ingest.Run(ctx)
		synctest.Wait()

		const messageCount = 4
		chats, remoteIDs := budgetBurstMessages(t, f, messageCount)

		for i := range chats {
			f.ingest.Reacted(ctx, "wa", chats[i].RemoteID, remoteIDs[i], []domain.Reaction{{Emoji: "👍", Count: 1}})
			time.Sleep(time.Millisecond)
		}

		time.Sleep(300 * time.Millisecond) // past every message's own debounce window
		synctest.Wait()

		early := takeDataOf(f.published, app.EventMessageUpdated)
		if len(early) >= messageCount {
			t.Fatalf("message.updated events right after the debounce window = %d, want fewer than %d: the shared budget should still be holding some of this burst back", len(early), messageCount)
		}
		if len(early) == 0 {
			t.Fatalf("message.updated events right after the debounce window = 0, want at least one: the budget starts full, so ordinary-sized progress should not be delayed")
		}

		time.Sleep(5 * time.Second) // comfortably enough for the budget to refill and drain the rest
		synctest.Wait()

		later := takeDataOf(f.published, app.EventMessageUpdated)
		if got := len(early) + len(later); got != messageCount {
			t.Fatalf("total message.updated events = %d, want exactly %d: one per message, none dropped", got, messageCount)
		}

		seen := map[string]int{}
		for _, d := range append(early, later...) {
			msg, ok := d.(domain.Message)
			if !ok {
				t.Fatalf("event data = %T, want domain.Message", d)
			}
			seen[msg.ID]++
			if len(msg.Reactions) != 1 || msg.Reactions[0].Count != 1 {
				t.Errorf("message %s reactions = %+v, want the reaction applied", msg.ID, msg.Reactions)
			}
		}
		for id, n := range seen {
			if n != 1 {
				t.Errorf("message %s published %d times, want exactly once", id, n)
			}
		}
	})
}

// TestDeleted_CancelsABudgetQueuedUpdate confirms a message still
// waiting on the shared budget, past its own debounce window, still
// never publishes once deleted.
func TestDeleted_CancelsABudgetQueuedUpdate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t, false)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		go f.ingest.Run(ctx)
		synctest.Wait()

		const messageCount = 4
		chats, remoteIDs := budgetBurstMessages(t, f, messageCount)

		for i := range chats {
			f.ingest.Reacted(ctx, "wa", chats[i].RemoteID, remoteIDs[i], []domain.Reaction{{Emoji: "👍", Count: 1}})
			time.Sleep(time.Millisecond)
		}

		time.Sleep(300 * time.Millisecond) // past every message's own debounce window
		synctest.Wait()

		early := takeDataOf(f.published, app.EventMessageUpdated)
		if len(early) >= messageCount {
			t.Fatalf("message.updated events right after the debounce window = %d, want fewer than %d: the last message should still be queued on the budget", len(early), messageCount)
		}

		// The last message flushes last (see budgetBurstMessages'
		// strictly increasing deadlines), so it is always among
		// whatever the budget could not yet afford.
		last := messageCount - 1
		f.ingest.Deleted(ctx, "wa", []string{chats[last].RemoteID}, []string{remoteIDs[last]})
		f.published.take() // forget message.removed and any conversation.updated from the deletion

		time.Sleep(5 * time.Second) // comfortably past when the budget would otherwise have refilled enough for it
		synctest.Wait()

		for _, d := range takeDataOf(f.published, app.EventMessageUpdated) {
			msg, ok := d.(domain.Message)
			if ok && msg.RemoteID == remoteIDs[last] {
				t.Errorf("message.updated published for %s, want none: it was deleted while still queued on the budget", remoteIDs[last])
			}
		}
	})
}

// TestIngestRun_StopsABudgetQueuedUpdateOnShutdown confirms a message
// still budget-queued when ctx is cancelled never publishes, and Run
// still returns promptly: the budget-refill loop must stop too.
func TestIngestRun_StopsABudgetQueuedUpdateOnShutdown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t, false)
		ctx, cancel := context.WithCancel(t.Context())
		chat := f.conversation(t, "chat", "Alex", domain.KindDirect)
		f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming("in-1", bigIncomingText))
		f.published.take()

		runDone := make(chan struct{})
		go func() {
			f.ingest.Run(ctx)
			close(runDone)
		}()
		synctest.Wait()

		// A second, equally large message takes up most of the
		// budget first, so the first message's own reaction - whose
		// debounce window elapses right after - has nothing left to
		// spend and is still sitting in the queue when ctx is
		// cancelled below.
		chat2 := f.conversation(t, "chat2", "Blair", domain.KindDirect)
		f.ingest.Incoming(ctx, "wa", chat2.RemoteID, incoming("in-2", bigIncomingText))
		f.published.take()

		f.ingest.Reacted(ctx, "wa", chat2.RemoteID, "in-2", []domain.Reaction{{Emoji: "👍", Count: 1}})
		time.Sleep(time.Millisecond)
		f.ingest.Reacted(ctx, "wa", chat.RemoteID, "in-1", []domain.Reaction{{Emoji: "👍", Count: 1}})

		cancel()
		synctest.Wait()

		select {
		case <-runDone:
		default:
			t.Fatal("Run did not return after the root context was cancelled")
		}

		time.Sleep(5 * time.Second) // comfortably past when the budget would otherwise have refilled enough
		synctest.Wait()

		for _, d := range takeDataOf(f.published, app.EventMessageUpdated) {
			msg, ok := d.(domain.Message)
			if ok && msg.RemoteID == "in-1" {
				t.Errorf("message.updated published for in-1 after shutdown, want none: it was still queued on the budget when Run stopped")
			}
		}
	})
}

// TestPollUpdated_SharesTheMessageUpdateBudgetWithReactions confirms a
// poll vote and a reaction compete for the same shared budget, not a
// budget each, since both go through scheduleMessageUpdate.
func TestPollUpdated_SharesTheMessageUpdateBudgetWithReactions(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t, false)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		go f.ingest.Run(ctx)
		synctest.Wait()

		chats, remoteIDs := budgetBurstMessages(t, f, 3)

		pollChat := f.conversation(t, "pollchat", "Robin", domain.KindDirect)
		pollMsg := incoming("poll1", bigIncomingText)
		pollMsg.Media = &domain.Media{Kind: domain.MediaPoll, Poll: &domain.Poll{
			Question: "q?", Options: []domain.PollOption{{ID: "a", Text: "yes"}, {ID: "b", Text: "no"}},
		}}
		f.ingest.Incoming(ctx, "wa", pollChat.RemoteID, pollMsg)
		f.published.take()

		for i := range chats {
			f.ingest.Reacted(ctx, "wa", chats[i].RemoteID, remoteIDs[i], []domain.Reaction{{Emoji: "👍", Count: 1}})
			time.Sleep(time.Millisecond)
		}
		f.ingest.PollUpdated(ctx, "wa", pollChat.RemoteID, "poll1", domain.Poll{
			Question: "q?",
			Options:  []domain.PollOption{{ID: "a", Text: "yes", Votes: 1}, {ID: "b", Text: "no"}},
		})

		time.Sleep(300 * time.Millisecond) // past every subject's own debounce window
		synctest.Wait()

		early := takeDataOf(f.published, app.EventMessageUpdated)
		if len(early) >= 4 {
			t.Fatalf("message.updated events right after the debounce window = %d, want fewer than 4: the poll vote and the reactions share one budget", len(early))
		}

		time.Sleep(5 * time.Second) // comfortably enough for the budget to refill and drain the rest
		synctest.Wait()

		var pollPublished bool
		for _, d := range append(early, takeDataOf(f.published, app.EventMessageUpdated)...) {
			msg, ok := d.(domain.Message)
			if ok && msg.RemoteID == "poll1" {
				pollPublished = true
				if msg.Media == nil || msg.Media.Poll == nil || msg.Media.Poll.Options[0].Votes != 1 {
					t.Errorf("poll message published = %+v, want option a at 1 vote", msg.Media)
				}
			}
		}
		if !pollPublished {
			t.Error("the poll vote was never published, even after the budget had comfortably refilled")
		}
	})
}

// indexOf returns the position, in publish order, of the first event
// named name whose data satisfies match, or -1: used below to check
// one event published before another across different event names,
// which fakePublisher's own take and lastOf cannot show.
func indexOf(p *fakePublisher, name string, match func(any) bool) int {
	p.mu.Lock()
	defer p.mu.Unlock()

	for i, n := range p.names {
		if n == name && match(p.data[i]) {
			return i
		}
	}

	return -1
}

// TestIncoming_PublishesASmallMessageAtOnceEvenUnderSynctest confirms
// ordinary-sized traffic is never visibly delayed by the shared
// budget queueAdded now routes message.added through: it must publish
// before Incoming even returns, with no wait for a budget refill tick.
func TestIncoming_PublishesASmallMessageAtOnceEvenUnderSynctest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, ctx := freshFixture(t)
		chat := f.conversation(t, "chat", "Alex", domain.KindDirect)

		f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming("in-1", "hi"))

		got, ok := f.published.lastOf(app.EventMessageAdded).(domain.Message)
		if !ok || got.RemoteID != "in-1" {
			t.Fatalf("message.added published at once = %+v, %v, want in-1 with no synctest.Wait or sleep needed", got, ok)
		}
	})
}

// TestIncoming_PacesALargeBurstThroughTheSharedByteBudget reproduces
// the security finding directly: a reconnect backlog, or a history
// load, of many large messages must pace through the same shared
// budget messageUpdates already uses, publishing every one eventually
// and in arrival order, rather than flooding the UI with the whole
// backlog at once.
func TestIncoming_PacesALargeBurstThroughTheSharedByteBudget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t, false)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		go f.ingest.Run(ctx)
		synctest.Wait()

		const messageCount = 300
		remoteIDs := make([]string, messageCount)
		chats := make([]domain.Conversation, messageCount)
		for i := range remoteIDs {
			remoteIDs[i] = fmt.Sprintf("m%d", i)
			chats[i] = f.conversation(t, fmt.Sprintf("chat%d", i), "Alex", domain.KindDirect)
		}
		// f.conversation forgets published events on every call, so the
		// burst itself runs only after every conversation already
		// exists: nothing here must wipe out an added event this test
		// still needs to see.
		for i := range chats {
			f.ingest.Incoming(ctx, "wa", chats[i].RemoteID, incoming(remoteIDs[i], bigIncomingText))
		}

		early := takeDataOf(f.published, app.EventMessageAdded)
		if len(early) == 0 {
			t.Fatal("message.added events right after the burst = 0, want at least one: the budget starts full, so ordinary progress should not be delayed")
		}
		if len(early) >= messageCount {
			t.Fatalf("message.added events right after the burst = %d, want fewer than %d: the shared budget should still be holding most of this burst back", len(early), messageCount)
		}

		time.Sleep(10 * time.Minute) // comfortably enough for the budget to drain the rest
		synctest.Wait()

		later := takeDataOf(f.published, app.EventMessageAdded)
		if got := len(early) + len(later); got != messageCount {
			t.Fatalf("total message.added events = %d, want exactly %d: every one, eventually, none dropped", got, messageCount)
		}

		got := make([]string, 0, messageCount)
		for _, d := range append(early, later...) {
			msg, ok := d.(domain.Message)
			if !ok {
				t.Fatalf("event data = %T, want domain.Message", d)
			}
			got = append(got, msg.RemoteID)
		}
		if !slices.Equal(got, remoteIDs) {
			t.Errorf("message.added order = %v, want strict arrival order %v", got, remoteIDs)
		}
	})
}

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
