package domain_test

// limits_disappearingtimer_test.go covers domain.ValidDisappearingTimer,
// kept apart from limits_test.go the same way limits_conversation_test.go
// and limits_messageid_test.go already are.

import (
	"testing"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// TestValidDisappearingTimer_AcceptsZeroAndOrdinaryDurations confirms
// off (0) and a real service's own standard durations pass.
func TestValidDisappearingTimer_AcceptsZeroAndOrdinaryDurations(t *testing.T) {
	t.Parallel()

	tests := map[string]int64{
		"off":           0,
		"24 hours":      86400,
		"7 days":        604800,
		"90 days":       7776000,
		"one year, max": domain.MaxDisappearingTimerSeconds,
	}

	for name, seconds := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if !domain.ValidDisappearingTimer(seconds) {
				t.Errorf("ValidDisappearingTimer(%d) = false, want true", seconds)
			}
		})
	}
}

// TestValidDisappearingTimer_RejectsNegativeOrAbsurdValues confirms a
// corrupt or hostile report - a negative value, or one far beyond any
// real service's own timer options - is refused.
func TestValidDisappearingTimer_RejectsNegativeOrAbsurdValues(t *testing.T) {
	t.Parallel()

	tests := map[string]int64{
		"negative one":            -1,
		"a large negative value":  -604800,
		"one second past the cap": domain.MaxDisappearingTimerSeconds + 1,
		"far beyond any real cap": 1 << 40,
	}

	for name, seconds := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if domain.ValidDisappearingTimer(seconds) {
				t.Errorf("ValidDisappearingTimer(%d) = true, want false", seconds)
			}
		})
	}
}
