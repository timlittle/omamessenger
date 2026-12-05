package store_test

import (
	"slices"
	"testing"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

func TestSetPoll_StoresAFreshPollOnAMessageWithNoMedia(t *testing.T) {
	t.Parallel()

	s, _ := openChatStore(t)
	ctx := t.Context()
	addMessages(t, s, domain.Message{ID: "m1", ConversationID: "chat", RemoteID: "r1", Text: "[Poll: Lunch?]", Created: 1})

	poll := domain.Poll{Question: "Lunch?", Options: []domain.PollOption{{ID: "a", Text: "Pizza"}}}
	got, found, changed, err := s.SetPoll(ctx, "chat", "r1", poll)
	if err != nil || !found || !changed || got.Media == nil || got.Media.Poll == nil {
		t.Fatalf("SetPoll = %+v, found %t, changed %t, %v", got, found, changed, err)
	}
	if got.Media.Kind != domain.MediaPoll || got.Media.Poll.Question != "Lunch?" {
		t.Errorf("stored media = %+v, want a poll asking Lunch?", got.Media)
	}

	stored, err := s.Message(ctx, "m1")
	if err != nil || stored.Media == nil || stored.Media.Poll == nil || stored.Media.Poll.Question != "Lunch?" {
		t.Errorf("reloaded message = %+v, %v", stored, err)
	}
}

func TestSetPoll_MergesATalliesOnlyUpdateOntoTheStoredPoll(t *testing.T) {
	t.Parallel()

	s, _ := openChatStore(t)
	ctx := t.Context()
	first := &domain.Media{Kind: domain.MediaPoll, Poll: &domain.Poll{
		Question: "Lunch?", Options: []domain.PollOption{{ID: "a", Text: "Pizza"}, {ID: "b", Text: "Salad"}},
	}}
	addMessages(t, s, domain.Message{ID: "m1", ConversationID: "chat", RemoteID: "r1", Text: "[Poll: Lunch?]", Media: first, Created: 1})

	update := domain.Poll{Options: []domain.PollOption{{ID: "a", Votes: 2, Chosen: true}, {ID: "b", Votes: 1}}, TotalVoters: 3}
	got, found, changed, err := s.SetPoll(ctx, "chat", "r1", update)
	if err != nil || !found || !changed {
		t.Fatalf("SetPoll = %+v, found %t, changed %t, %v", got, found, changed, err)
	}

	if got.Media.Poll.Question != "Lunch?" {
		t.Errorf("Question = %q, want kept from the first report", got.Media.Poll.Question)
	}
	want := []domain.PollOption{{ID: "a", Text: "Pizza", Votes: 2, Chosen: true}, {ID: "b", Text: "Salad", Votes: 1}}
	if !slices.Equal(got.Media.Poll.Options, want) {
		t.Errorf("Options = %+v, want %+v", got.Media.Poll.Options, want)
	}
	if got.Media.Poll.TotalVoters != 3 {
		t.Errorf("TotalVoters = %d, want 3", got.Media.Poll.TotalVoters)
	}
}

// TestSetPoll_IgnoresARelabelOfAnAlreadyStoredPoll confirms a later
// report naming a different question or swapped option text, such as
// a re-send of the poll's creation message, never overwrites what the
// first report stored.
func TestSetPoll_IgnoresARelabelOfAnAlreadyStoredPoll(t *testing.T) {
	t.Parallel()

	s, _ := openChatStore(t)
	ctx := t.Context()
	first := &domain.Media{Kind: domain.MediaPoll, Poll: &domain.Poll{
		Question: "Lunch?", Options: []domain.PollOption{{ID: "a", Text: "Pizza"}, {ID: "b", Text: "Salad"}},
	}}
	addMessages(t, s, domain.Message{ID: "m1", ConversationID: "chat", RemoteID: "r1", Text: "[Poll: Lunch?]", Media: first, Created: 1})

	relabel := domain.Poll{
		Question: "Dinner?",
		Options:  []domain.PollOption{{ID: "a", Text: "Salad"}, {ID: "b", Text: "Pizza"}},
	}
	got, found, _, err := s.SetPoll(ctx, "chat", "r1", relabel)
	if err != nil || !found {
		t.Fatalf("SetPoll(relabel) = found %t, %v", found, err)
	}
	if got.Media.Poll.Question != "Lunch?" {
		t.Errorf("Question = %q, want kept as first stored", got.Media.Poll.Question)
	}
	if got.Media.Poll.Options[0].Text != "Pizza" || got.Media.Poll.Options[1].Text != "Salad" {
		t.Errorf("Options = %+v, want unchanged order and text", got.Media.Poll.Options)
	}
}

func TestSetPoll_IgnoresAMessageThatIsNotStored(t *testing.T) {
	t.Parallel()

	s, _ := openChatStore(t)
	ctx := t.Context()

	got, found, changed, err := s.SetPoll(ctx, "chat", "missing", domain.Poll{Question: "Lunch?"})
	if err != nil || found || changed || got.ID != "" {
		t.Fatalf("SetPoll(missing) = %+v, found %t, changed %t, %v; want ignored", got, found, changed, err)
	}
}

// TestSetPoll_ReportsUnchangedForTheSameTally confirms a repeated
// report of the exact tally already stored - a service resending its
// own poll state without any vote actually moving - leaves changed
// false, so a caller can skip republishing this message.
func TestSetPoll_ReportsUnchangedForTheSameTally(t *testing.T) {
	t.Parallel()

	s, _ := openChatStore(t)
	ctx := t.Context()
	first := &domain.Media{Kind: domain.MediaPoll, Poll: &domain.Poll{
		Question: "Lunch?", Options: []domain.PollOption{{ID: "a", Text: "Pizza", Votes: 2}},
	}}
	addMessages(t, s, domain.Message{ID: "m1", ConversationID: "chat", RemoteID: "r1", Text: "[Poll: Lunch?]", Media: first, Created: 1})

	update := domain.Poll{Options: []domain.PollOption{{ID: "a", Votes: 2}}}
	got, found, changed, err := s.SetPoll(ctx, "chat", "r1", update)
	if err != nil || !found || changed || got.Media.Poll.Options[0].Votes != 2 {
		t.Fatalf("SetPoll(same tally) = %+v, found %t, changed %t, %v; want found, unchanged", got, found, changed, err)
	}
}
