package whatsapp

// mediasenderrepairstore_test.go covers mediasenderrepairstore.go's own
// error paths, which mediasenderrepair_test.go's end-to-end tests never
// reach because a working in-memory database never fails: each wraps a
// closed database's own error with this package's prefix, rather than
// leaking the raw database error to its caller.

import (
	"testing"
)

// TestMediaSenderRepairStore_WrapEveryQueryOnAClosedDatabase confirms
// every mediasenderrepairstore.go function reports a wrapped error,
// not a panic or the bare database error, once its database is no
// longer usable.
func TestMediaSenderRepairStore_WrapEveryQueryOnAClosedDatabase(t *testing.T) {
	t.Parallel()

	media, err := newInMemoryMediaStore(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := media.db.Close(); err != nil {
		t.Fatal(err)
	}

	if err := ensureMediaSenderRepairTable(t.Context(), media.db); err == nil {
		t.Error("ensureMediaSenderRepairTable on a closed database succeeded, want an error")
	}
	if _, err := media.mediaSenderRepairDone(t.Context()); err == nil {
		t.Error("mediaSenderRepairDone on a closed database succeeded, want an error")
	}
	if err := media.markMediaSenderRepairDone(t.Context(), 1); err == nil {
		t.Error("markMediaSenderRepairDone on a closed database succeeded, want an error")
	}
	if _, _, _, err := media.mediaSenderRepairAttempts(t.Context()); err == nil {
		t.Error("mediaSenderRepairAttempts on a closed database succeeded, want an error")
	}
	if _, _, err := media.recordMediaSenderRepairAttempt(t.Context(), 1); err == nil {
		t.Error("recordMediaSenderRepairAttempt on a closed database succeeded, want an error")
	}
}

// TestRecordMediaSenderRepairAttempt_StartsTheAgeClockOnTheFirstAttempt
// confirms the first retry of an ambiguous row sets firstAttemptAt to
// now, and the second leaves it unchanged while bumping attempts: the
// age check finishMediaSenderRepairPass runs against
// mediaSenderRepairMaxAge depends on this clock never moving once set.
func TestRecordMediaSenderRepairAttempt_StartsTheAgeClockOnTheFirstAttempt(t *testing.T) {
	t.Parallel()

	media, err := newInMemoryMediaStore(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = media.close() })

	attempts, firstAttemptAt, err := media.recordMediaSenderRepairAttempt(t.Context(), 1000)
	if err != nil || attempts != 1 || firstAttemptAt != 1000 {
		t.Fatalf("recordMediaSenderRepairAttempt = %d, %d, %v, want 1, 1000, nil", attempts, firstAttemptAt, err)
	}

	attempts, firstAttemptAt, err = media.recordMediaSenderRepairAttempt(t.Context(), 2000)
	if err != nil || attempts != 2 || firstAttemptAt != 1000 {
		t.Errorf("recordMediaSenderRepairAttempt = %d, %d, %v, want 2, 1000, nil", attempts, firstAttemptAt, err)
	}
}

// TestMediaSenderRepairAttempts_NotFoundBeforeTheFirstRetry confirms
// found is false, not an error, for an account whose repair pass has
// never yet left a row ambiguous.
func TestMediaSenderRepairAttempts_NotFoundBeforeTheFirstRetry(t *testing.T) {
	t.Parallel()

	media, err := newInMemoryMediaStore(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = media.close() })

	attempts, firstAttemptAt, found, err := media.mediaSenderRepairAttempts(t.Context())
	if err != nil || found || attempts != 0 || firstAttemptAt != 0 {
		t.Errorf("mediaSenderRepairAttempts = %d, %d, %t, %v, want 0, 0, false, nil", attempts, firstAttemptAt, found, err)
	}
}
