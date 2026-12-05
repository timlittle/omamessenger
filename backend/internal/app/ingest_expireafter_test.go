// ingest_expireafter_test.go confirms Ingest validates a message's own
// disappearing timer, not just a chat-wide one, before it ever reaches
// armExpiry: a security review found a connector-reported ExpireAfter
// was never checked, so a hostile sender could arm a timer years long
// and leave the row pending indefinitely (see docs/decisions.md).
package app_test

import (
	"testing"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// TestIncoming_DropsAnOutOfRangeExpireAfterBeforeArming confirms a
// message arriving with an out-of-range ExpireAfter is stored with no
// expiry at all, rather than armed for years in the future.
func TestIncoming_DropsAnOutOfRangeExpireAfterBeforeArming(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	chat := f.conversation(t, "chat", "Chat", domain.KindDirect)

	m := incoming("r1", "hi")
	m.ExpireAfter = domain.MaxDisappearingTimerSeconds + 1
	f.ingest.Incoming(ctx, "wa", chat.RemoteID, m)

	stored, err := f.store.MessageByRemote(ctx, chat.ID, "r1")
	if err != nil {
		t.Fatalf("MessageByRemote: %v", err)
	}
	if stored.ExpireAfter != 0 || stored.ExpiresAt != 0 {
		t.Errorf("stored = %+v, want no expiry armed for an out-of-range ExpireAfter", stored)
	}
}

// TestIncoming_ArmsAnInRangeExpireAfter confirms the same path still
// arms a real, in-range disappearing timer, so the fix above does not
// break the ordinary case.
func TestIncoming_ArmsAnInRangeExpireAfter(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	chat := f.conversation(t, "chat", "Chat", domain.KindDirect)

	m := incoming("r1", "hi")
	m.ExpireAfter = 60
	f.ingest.Incoming(ctx, "wa", chat.RemoteID, m)

	stored, err := f.store.MessageByRemote(ctx, chat.ID, "r1")
	if err != nil {
		t.Fatalf("MessageByRemote: %v", err)
	}
	if stored.ExpireAfter != 60 || stored.ExpiresAt == 0 {
		t.Errorf("stored = %+v, want a 60-second expiry armed", stored)
	}
}
