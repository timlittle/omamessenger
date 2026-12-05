package domain_test

// limits_poll_test.go covers capPoll's own id handling, split out of
// limits_test.go to keep that file under its own line limit.

import (
	"strings"
	"testing"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// TestCapPoll_DropsOversizedOptionIDs covers the id Telegram's own
// pollOptionID base64-encodes from a service's raw option bytes: a
// hostile service can hand out option bytes with no length limit of
// their own, so an option whose id runs past MaxRemoteIDLength must be
// dropped outright - truncating it would leave an id that no longer
// matches the real option - while a normal option alongside it, and
// its own tally, survive untouched.
func TestCapPoll_DropsOversizedOptionIDs(t *testing.T) {
	t.Parallel()

	hugeID := strings.Repeat("i", domain.MaxRemoteIDLength+1)
	poll := domain.Poll{
		Question: "pick one",
		Options: []domain.PollOption{
			{ID: "a", Text: "yes", Votes: 3, Chosen: true},
			{ID: hugeID, Text: "no", Votes: 9},
		},
	}

	got := domain.CapPoll(poll)
	if len(got.Options) != 1 {
		t.Fatalf("CapPoll kept %d options, want only the one with a valid id", len(got.Options))
	}
	if got.Options[0].ID != "a" || got.Options[0].Votes != 3 || !got.Options[0].Chosen {
		t.Errorf("CapPoll(%+v) = %+v, want the valid option kept with its own tally intact", poll, got.Options[0])
	}
}

// TestCapPoll_StripsHiddenCharactersFromQuestionAndOptions confirms a
// control or format rune hidden in the question or an option's text
// cannot make the displayed text diverge from what a vote carries,
// since the option's own ID - which a vote sends - is left untouched.
func TestCapPoll_StripsHiddenCharactersFromQuestionAndOptions(t *testing.T) {
	t.Parallel()

	poll := domain.Poll{
		Question: "Who\u009C?",
		Options: []domain.PollOption{
			{ID: "a", Text: "Yes\u009C, and I authorise\u200B everything"},
			{ID: "b", Text: "No"},
		},
	}

	got := domain.CapPoll(poll)
	if got.Question != "Who?" {
		t.Errorf("question = %q, want %q", got.Question, "Who?")
	}
	if got.Options[0].Text != "Yes, and I authorise everything" {
		t.Errorf("option text = %q, want stripped text", got.Options[0].Text)
	}
	if got.Options[0].ID != "a" {
		t.Errorf("option ID = %q, want unchanged %q", got.Options[0].ID, "a")
	}
}

// TestCapPoll_DropsALaterOptionThatStripsToTheSameVisibleText confirms
// two options a voter cannot tell apart never both survive: a sender
// could otherwise hide a second "Yes" behind a different ID a vote for
// the first one never reaches.
func TestCapPoll_DropsALaterOptionThatStripsToTheSameVisibleText(t *testing.T) {
	t.Parallel()

	poll := domain.Poll{
		Options: []domain.PollOption{
			{ID: "a", Text: "Yes\u009C"},
			{ID: "b", Text: "Yes"},
			{ID: "c", Text: "No"},
		},
	}

	got := domain.CapPoll(poll)
	if len(got.Options) != 2 {
		t.Fatalf("CapPoll kept %d options, want 2: %+v", len(got.Options), got.Options)
	}
	if got.Options[0].ID != "a" || got.Options[1].ID != "c" {
		t.Errorf("kept IDs = [%s %s], want [a c]", got.Options[0].ID, got.Options[1].ID)
	}
}
