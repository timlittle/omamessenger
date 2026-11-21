package domain_test

import (
	"testing"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// TestCapReactions_StripsControlAndFormatCharactersFromEmoji confirms
// a reaction's own emoji text gets the same control/C1/bidi strip a
// display name does, rather than reaching the UI with a hidden
// character inside it.
func TestCapReactions_StripsControlAndFormatCharactersFromEmoji(t *testing.T) {
	t.Parallel()

	rightToLeftOverride := string(rune(0x202E))
	reactions := []domain.Reaction{{Emoji: "👍" + rightToLeftOverride, Count: 1}}

	got := domain.CapReactions(reactions)
	if len(got) != 1 || got[0].Emoji != "👍" {
		t.Errorf("CapReactions(%+v) = %+v, want the override stripped from the emoji", reactions, got)
	}
}
