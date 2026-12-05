package app_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/timlittle/omamessenger/backend/internal/app"
	"github.com/timlittle/omamessenger/backend/internal/connector"
	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// TestPollUpdated_UpdatesTheStoredPollAndPublishes confirms the store
// update is immediate, while the event it publishes is coalesced: it
// only appears once coalesceWindow has passed (see
// Ingest.scheduleMessageUpdate).
func TestPollUpdated_UpdatesTheStoredPollAndPublishes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t, false)
		ctx := t.Context()
		chat := f.conversation(t, "chat", "Alex", domain.KindDirect)
		m := incoming("e1", "[Poll: Lunch?]")
		m.Media = &domain.Media{Kind: domain.MediaPoll, Poll: &domain.Poll{
			Question: "Lunch?", Options: []domain.PollOption{{ID: "a", Text: "Pizza"}},
		}}
		f.ingest.Incoming(ctx, "wa", chat.RemoteID, m)
		f.published.take()

		f.ingest.PollUpdated(ctx, "wa", chat.RemoteID, "e1", domain.Poll{
			Options: []domain.PollOption{{ID: "a", Votes: 2, Chosen: true}}, TotalVoters: 2,
		})

		time.Sleep(time.Second)
		synctest.Wait()

		if got := f.published.take(); !slices.Equal(got, []string{app.EventMessageUpdated}) {
			t.Errorf("events = %v, want %v", got, []string{app.EventMessageUpdated})
		}

		messages, _, err := f.store.Messages(ctx, chat.ID, "", 10)
		if err != nil || len(messages) != 1 || messages[0].Media == nil || messages[0].Media.Poll == nil {
			t.Fatalf("messages = %+v, %v", messages, err)
		}
		poll := messages[0].Media.Poll
		if poll.Question != "Lunch?" || poll.TotalVoters != 2 || poll.Options[0].Votes != 2 || !poll.Options[0].Chosen {
			t.Errorf("poll = %+v, want the question kept and the tally updated", poll)
		}
	})
}

// TestPollUpdated_SkipsPublishingWhenTheTallyIsUnchanged reproduces a
// service resending its own poll state without any vote actually
// moving: it must never publish a fresh message.updated event.
func TestPollUpdated_SkipsPublishingWhenTheTallyIsUnchanged(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t, false)
		ctx := t.Context()
		chat := f.conversation(t, "chat", "Alex", domain.KindDirect)
		m := incoming("e1", "[Poll: Lunch?]")
		m.Media = &domain.Media{Kind: domain.MediaPoll, Poll: &domain.Poll{
			Question: "Lunch?", Options: []domain.PollOption{{ID: "a", Text: "Pizza", Votes: 1}},
		}}
		f.ingest.Incoming(ctx, "wa", chat.RemoteID, m)
		f.published.take()

		f.ingest.PollUpdated(ctx, "wa", chat.RemoteID, "e1", domain.Poll{Options: []domain.PollOption{{ID: "a", Votes: 1}}})

		time.Sleep(time.Second)
		synctest.Wait()

		if got := f.published.take(); len(got) != 0 {
			t.Errorf("events = %v, want none for an unchanged poll tally", got)
		}
	})
}

// TestPollUpdated_CapsOptionCountAndText reproduces a live poll update
// reporting more options, or longer option text, than domain's own
// caps allow: a vote or tally reported this way, without a full
// message, must never bypass the same caps domain.SanitizeIncoming
// gives a poll arriving as part of one.
func TestPollUpdated_CapsOptionCountAndText(t *testing.T) {
	t.Parallel()

	f := newFixture(t, false)
	ctx := t.Context()
	chat := f.conversation(t, "chat", "Alex", domain.KindDirect)
	m := incoming("e1", "[Poll: Lunch?]")
	m.Media = &domain.Media{Kind: domain.MediaPoll, Poll: &domain.Poll{
		Question: "Lunch?", Options: []domain.PollOption{{ID: "a", Text: "Pizza"}},
	}}
	f.ingest.Incoming(ctx, "wa", chat.RemoteID, m)
	f.published.take()

	options := make([]domain.PollOption, domain.MaxPollOptions+20)
	for i := range options {
		options[i] = domain.PollOption{ID: fmt.Sprintf("o%d", i), Text: fmt.Sprintf("%d", i) + strings.Repeat("x", domain.MaxPollOptionTextLength+10)}
	}
	f.ingest.PollUpdated(ctx, "wa", chat.RemoteID, "e1", domain.Poll{
		Question: strings.Repeat("q", domain.MaxPollQuestionLength+10), Options: options,
	})

	messages, _, err := f.store.Messages(ctx, chat.ID, "", 10)
	if err != nil || len(messages) != 1 || messages[0].Media == nil || messages[0].Media.Poll == nil {
		t.Fatalf("messages = %+v, %v", messages, err)
	}
	poll := messages[0].Media.Poll
	if got := len(poll.Options); got != domain.MaxPollOptions {
		t.Errorf("stored %d poll options, want exactly %d", got, domain.MaxPollOptions)
	}
	if n := domain.UTF16Len(poll.Question); n > domain.MaxPollQuestionLength {
		t.Errorf("poll question is %d UTF-16 units, want at most %d", n, domain.MaxPollQuestionLength)
	}
	for _, o := range poll.Options {
		if n := domain.UTF16Len(o.Text); n > domain.MaxPollOptionTextLength {
			t.Errorf("poll option text is %d UTF-16 units, want at most %d", n, domain.MaxPollOptionTextLength)
		}
	}
}

func TestPollUpdated_IgnoresUnknownConversationsAndMessages(t *testing.T) {
	t.Parallel()

	f := newFixture(t, false)
	ctx := t.Context()
	chat := f.conversation(t, "chat", "Alex", domain.KindDirect)

	f.ingest.PollUpdated(ctx, "wa", "nowhere", "e1", domain.Poll{Question: "Lunch?"})
	f.ingest.PollUpdated(ctx, "wa", chat.RemoteID, "missing", domain.Poll{Question: "Lunch?"})

	if len(f.published.take()) != 0 {
		t.Error("an unknown poll update published an event")
	}
}

// TestPollUpdatedBy_DropsAPollFromADifferentSender is defence in depth
// for the WhatsApp connector's own id-reuse fix (see keys.go's
// putMessageKey): a connector's local record of who owns a message's
// poll can have been poisoned before that fix shipped and stay that
// way, so a poll update whose connector-level record still agrees with
// the poisoned sender must still never attach to this message, because
// its own stored sender is checked again.
func TestPollUpdatedBy_DropsAPollFromADifferentSender(t *testing.T) {
	t.Parallel()

	f := newFixture(t, false)
	ctx := t.Context()
	chat := f.conversation(t, "chat", "Alex", domain.KindDirect)
	f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming("e1", "ordinary text"))
	f.published.take()

	f.ingest.PollUpdatedBy(ctx, connector.PollActorUpdate{
		AccountID: "wa", ConversationRemoteID: chat.RemoteID, MessageRemoteID: "e1", ActorIDs: []string{"mallory"},
		Poll: domain.Poll{Question: "Forged poll?", Options: []domain.PollOption{{ID: "a", Text: "Yes"}}},
	})

	if got := f.published.take(); len(got) != 0 {
		t.Errorf("events = %v, want none for a poll update from a different sender", got)
	}

	messages, _, err := f.store.Messages(ctx, chat.ID, "", 10)
	if err != nil || len(messages) != 1 || messages[0].Media != nil {
		t.Fatalf("messages = %+v, %v; want the message to stay a plain text message", messages, err)
	}
}

// TestPollUpdatedBy_AllowsAPollFromTheStoredSender confirms the
// genuine case still works: the actor named matches the message's own
// stored sender.
func TestPollUpdatedBy_AllowsAPollFromTheStoredSender(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t, false)
		ctx := t.Context()
		chat := f.conversation(t, "chat", "Alex", domain.KindDirect)
		m := incoming("e1", "[Poll: Lunch?]")
		m.Media = &domain.Media{Kind: domain.MediaPoll, Poll: &domain.Poll{
			Question: "Lunch?", Options: []domain.PollOption{{ID: "a", Text: "Pizza"}},
		}}
		f.ingest.Incoming(ctx, "wa", chat.RemoteID, m)
		f.published.take()

		f.ingest.PollUpdatedBy(ctx, connector.PollActorUpdate{
			AccountID: "wa", ConversationRemoteID: chat.RemoteID, MessageRemoteID: "e1", ActorIDs: []string{"alex"},
			Poll: domain.Poll{Options: []domain.PollOption{{ID: "a", Votes: 1}}, TotalVoters: 1},
		})

		time.Sleep(time.Second)
		synctest.Wait()

		if got := f.published.take(); !slices.Equal(got, []string{app.EventMessageUpdated}) {
			t.Errorf("events = %v, want %v", got, []string{app.EventMessageUpdated})
		}

		messages, _, err := f.store.Messages(ctx, chat.ID, "", 10)
		if err != nil || len(messages) != 1 || messages[0].Media == nil || messages[0].Media.Poll == nil {
			t.Fatalf("messages = %+v, %v", messages, err)
		}
		if messages[0].Media.Poll.TotalVoters != 1 {
			t.Errorf("poll = %+v, want the tally applied", messages[0].Media.Poll)
		}
	})
}
