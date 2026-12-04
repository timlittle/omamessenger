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
