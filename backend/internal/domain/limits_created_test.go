package domain_test

import (
	"testing"
	"time"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// TestClampCreated_PullsBackAnOutOfRangeTime checks that a negative
// time (an overflowed or corrupt timestamp) and a time far in the
// future (a connector bug, or a sender dating a message ahead to
// freeze its preview at the top) are both pulled back to now, while a
// time in the ordinary past, however old, is left alone.
func TestClampCreated_PullsBackAnOutOfRangeTime(t *testing.T) {
	t.Parallel()

	now := time.Now().UnixMilli()
	tests := []struct {
		name    string
		created int64
		wantNow bool
	}{
		{"negative", -1, true},
		{"far future", now + time.Hour.Milliseconds(), true},
		{"ordinary past", now - time.Hour.Milliseconds(), false},
		{"long ago", 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := domain.ClampCreated(tt.created)
			if tt.wantNow {
				if got < now || got > time.Now().UnixMilli() {
					t.Errorf("ClampCreated(%d) = %d, want clamped to now (~%d)", tt.created, got, now)
				}
				return
			}
			if got != tt.created {
				t.Errorf("ClampCreated(%d) = %d, want it left alone", tt.created, got)
			}
		})
	}
}
