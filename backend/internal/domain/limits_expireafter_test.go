// limits_expireafter_test.go covers SanitizeIncoming's own validation
// of a message's per-message disappearing timer, split out of
// limits_test.go to keep that file within the project's own
// line-length guideline.
package domain_test

import (
	"testing"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// TestSanitizeIncoming_DropsAnOutOfRangeExpireAfter confirms a
// sender's own per-message disappearing timer is held to the same
// range as a chat-wide one (domain.ValidDisappearingTimer): a security
// review found a message's own ExpireAfter was never checked at all,
// so a hostile value could arm a timer years long and leave the row
// pending indefinitely (see docs/decisions.md). A value already in
// range is left alone.
func TestSanitizeIncoming_DropsAnOutOfRangeExpireAfter(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		in   int64
		want int64
	}{
		{"in range", 60, 60},
		{"zero (off)", 0, 0},
		{"negative", -1, 0},
		{"far beyond any real service", domain.MaxDisappearingTimerSeconds + 1, 0},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := domain.SanitizeIncoming(domain.Message{ExpireAfter: tc.in})
			if got.ExpireAfter != tc.want {
				t.Errorf("SanitizeIncoming(ExpireAfter: %d).ExpireAfter = %d, want %d", tc.in, got.ExpireAfter, tc.want)
			}
		})
	}
}
