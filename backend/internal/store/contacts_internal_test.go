// This test uses package store, not store_test, because planting a
// contact whose own remote id is oversized or holds a NUL byte is not
// reachable through the public API any more: UpsertContact now
// refuses it outright (see TestUpsertContact_RejectsOversizedRemoteID
// in contacts_test.go). A row shaped this way can still exist from
// before that refusal shipped, so a raw insert plants one directly,
// the same way conversations_internal_test.go and migrate_remoteid_test.go do.
package store

import (
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// TestContact_TreatsAStoredOversizedOrNULRemoteIDAsNotFound confirms
// Contact reports domain.ErrNotFound, and Contacts drops the row
// from its list, for a contact whose own RemoteID is over
// domain.MaxRemoteIDLength bytes or holds a NUL (see docs/decisions.md).
func TestContact_TreatsAStoredOversizedOrNULRemoteIDAsNotFound(t *testing.T) {
	t.Parallel()

	s, err := Open(t.Context(), filepath.Join(t.TempDir(), "data", "messages.db"), nil)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })

	account := domain.Account{ID: "wa", Service: domain.ServiceWhatsApp, Name: "wa"}
	if err := s.UpsertAccount(t.Context(), account); err != nil {
		t.Fatalf("UpsertAccount: %v", err)
	}

	huge := strings.Repeat("9", domain.MaxRemoteIDLength+1)
	nulLed := "\x00" + strings.Repeat("9", 1000)
	if _, err := insertRawContacts(t, s.db, huge, nulLed); err != nil {
		t.Fatalf("insert: %v", err)
	}

	for _, id := range []string{huge, nulLed} {
		if _, err := s.Contact(t.Context(), "wa", id); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("Contact(%q) error = %v, want %v", id, err, domain.ErrNotFound)
		}
	}

	got, err := s.Contacts(t.Context(), "wa", "")
	if err != nil {
		t.Fatalf("Contacts: %v", err)
	}
	for _, c := range got {
		if c.RemoteID == huge || c.RemoteID == nulLed {
			t.Errorf("Contacts kept %q, want it dropped", c.RemoteID)
		}
	}
	if len(got) != 1 || got[0].RemoteID != "good-contact" {
		t.Errorf("Contacts = %+v, want only the ordinary contact kept", got)
	}
}

// insertRawContacts plants an ordinary contact alongside one with
// each of huge and nulLed as its own remote id, bypassing
// UpsertContact's own validation.
func insertRawContacts(t *testing.T, db *sql.DB, huge, nulLed string) (sql.Result, error) {
	t.Helper()

	return db.ExecContext(t.Context(), `INSERT INTO contacts(account_id,remote_id,name) VALUES
		('wa','good-contact','Good'),
		('wa',?,'Huge'),
		('wa',?,'NUL')`, huge, nulLed)
}
