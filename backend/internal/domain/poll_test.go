package domain_test

import (
	"testing"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// TestMergePoll_FirstUpdateIsReturnedAsGiven checks that a message with
// no poll yet just takes whatever the first update reports.
func TestMergePoll_FirstUpdateIsReturnedAsGiven(t *testing.T) {
	update := domain.Poll{Question: "Lunch?", Options: []domain.PollOption{{ID: "a", Text: "Pizza"}}}

	got := domain.MergePoll(nil, update)

	if got.Question != "Lunch?" || len(got.Options) != 1 || got.Options[0].Text != "Pizza" {
		t.Errorf("MergePoll(nil, update) = %+v, want update unchanged", got)
	}
}

// TestMergePoll_TalliesOnlyUpdateKeepsQuestionAndOptionText checks that
// a later update carrying only tallies, with no question or option
// text of its own, keeps what the poll was first reported with.
func TestMergePoll_TalliesOnlyUpdateKeepsQuestionAndOptionText(t *testing.T) {
	existing := domain.Poll{
		Question: "Lunch?", MultipleChoice: true,
		Options: []domain.PollOption{{ID: "a", Text: "Pizza"}, {ID: "b", Text: "Salad"}},
	}
	update := domain.Poll{
		Options:     []domain.PollOption{{ID: "a", Votes: 3, Chosen: true}, {ID: "b", Votes: 1}},
		TotalVoters: 4,
	}

	got := domain.MergePoll(&existing, update)

	if got.Question != "Lunch?" {
		t.Errorf("Question = %q, want kept from existing", got.Question)
	}
	if !got.MultipleChoice {
		t.Error("MultipleChoice = false, want kept from existing")
	}
	if got.Options[0].Text != "Pizza" || got.Options[1].Text != "Salad" {
		t.Errorf("Options = %+v, want text filled in from existing", got.Options)
	}
	if got.Options[0].Votes != 3 || !got.Options[0].Chosen {
		t.Errorf("Options[0] = %+v, want the update's own tally kept", got.Options[0])
	}
	if got.TotalVoters != 4 {
		t.Errorf("TotalVoters = %d, want 4", got.TotalVoters)
	}
}

// TestMergePoll_IgnoresANewQuestionOrOptionTextOnceAPollExists checks
// that an update naming a different question or relabelled options,
// such as a re-send of the poll's creation message, never overwrites
// what was first stored: a sender who resends a poll with swapped
// labels must not move votes already cast against the old ones.
func TestMergePoll_IgnoresANewQuestionOrOptionTextOnceAPollExists(t *testing.T) {
	existing := domain.Poll{
		Question: "Old?", MultipleChoice: true,
		Options: []domain.PollOption{{ID: "a", Text: "Yes"}, {ID: "b", Text: "No"}},
	}
	update := domain.Poll{
		Question: "New?", MultipleChoice: false,
		Options: []domain.PollOption{{ID: "a", Text: "No"}, {ID: "b", Text: "Yes"}},
	}

	got := domain.MergePoll(&existing, update)

	if got.Question != "Old?" || !got.MultipleChoice {
		t.Errorf("MergePoll changed the stored question or flag: %+v", got)
	}
	if got.Options[0].Text != "Yes" || got.Options[1].Text != "No" {
		t.Errorf("MergePoll relabelled stored options: %+v", got.Options)
	}
}

// TestMergePoll_IgnoresAnOptionIDTheStoredPollDoesNotHave checks that
// an update naming an option id absent from the stored poll is simply
// ignored, rather than adding or reordering an option.
func TestMergePoll_IgnoresAnOptionIDTheStoredPollDoesNotHave(t *testing.T) {
	existing := domain.Poll{
		Question: "Lunch?",
		Options:  []domain.PollOption{{ID: "a", Text: "Pizza"}},
	}
	update := domain.Poll{
		Options: []domain.PollOption{{ID: "a", Votes: 1}, {ID: "z", Text: "Bogus", Votes: 9}},
	}

	got := domain.MergePoll(&existing, update)

	if len(got.Options) != 1 || got.Options[0].ID != "a" || got.Options[0].Votes != 1 {
		t.Errorf("MergePoll = %+v, want only the existing option with its tally applied", got.Options)
	}
}

// TestMergePoll_StillAppliesClosedAndTotalVoters checks that a
// legitimate update, such as a tally changing or the poll closing,
// still takes effect even though the question and option text are
// now locked.
func TestMergePoll_StillAppliesClosedAndTotalVoters(t *testing.T) {
	existing := domain.Poll{
		Question: "Lunch?",
		Options:  []domain.PollOption{{ID: "a", Text: "Pizza"}},
	}
	update := domain.Poll{
		Options: []domain.PollOption{{ID: "a", Votes: 2, Chosen: true}}, Closed: true, TotalVoters: 2,
	}

	got := domain.MergePoll(&existing, update)

	if !got.Closed || got.TotalVoters != 2 {
		t.Errorf("MergePoll = %+v, want closed and the new voter count", got)
	}
	if got.Options[0].Votes != 2 || !got.Options[0].Chosen {
		t.Errorf("MergePoll = %+v, want the new tally", got.Options[0])
	}
}
