// This test uses package store, not store_test, because it drives
// migrate directly, the same reason migrate_test.go does.
package store

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// TestMigrate_RemovesOversizedStoredConversationsAndContacts confirms
// the migration that cleans up a remote id stored before
// domain.ValidConversation and domain.ValidContact checked its length
// (such as a WhatsApp JID whatsmeow's own parsing let grow well past
// any real chat's) removes an oversized conversation, its own
// messages and scheduled sends, and an oversized contact, while an
// ordinary conversation, its message and an ordinary contact are left
// alone.
func TestMigrate_RemovesOversizedStoredConversationsAndContacts(t *testing.T) {
	t.Parallel()

	db := openRaw(t, filepath.Join(t.TempDir(), "oversized-remote-ids.db"))
	// The cleanup is the last migration; stop one short so the pre-fix
	// rows below are still present for it to find.
	if err := migrate(t.Context(), db, migrations[:len(migrations)-1]); err != nil {
		t.Fatal(err)
	}

	insertRawAccount(t, db, "wa")
	huge := strings.Repeat("9", domain.MaxRemoteIDLength+1)

	for _, stmt := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO conversations(id,account_id,remote_id,kind,title) VALUES('good','wa','good-remote','direct','Good')`, nil},
		{`INSERT INTO conversations(id,account_id,remote_id,kind,title) VALUES('huge','wa',?,'direct','Huge')`, []any{huge}},
		{`INSERT INTO messages(id,conversation_id,text,outgoing,status,created) VALUES('m-good','good','hi',0,'received',1)`, nil},
		{`INSERT INTO messages(id,conversation_id,text,outgoing,status,created) VALUES('m-huge','huge','hi',0,'received',1)`, nil},
		{`INSERT INTO scheduled_messages(id,conversation_id,text,send_at,created) VALUES('s-huge','huge','later',1,1)`, nil},
		{`INSERT INTO contacts(account_id,remote_id,name) VALUES('wa','good-contact','Good')`, nil},
		{`INSERT INTO contacts(account_id,remote_id,name) VALUES('wa',?,'Huge')`, []any{huge}},
	} {
		if _, err := db.ExecContext(t.Context(), stmt.sql, stmt.args...); err != nil {
			t.Fatal(err)
		}
	}

	if err := migrate(t.Context(), db, migrations); err != nil {
		t.Fatal(err)
	}

	assertRowCount(t, db, `SELECT count(*) FROM conversations WHERE id='huge'`, 0)
	assertRowCount(t, db, `SELECT count(*) FROM messages WHERE id='m-huge'`, 0)
	assertRowCount(t, db, `SELECT count(*) FROM scheduled_messages WHERE id='s-huge'`, 0)
	assertRowCount(t, db, `SELECT count(*) FROM contacts WHERE remote_id=?`, 0, huge)

	assertRowCount(t, db, `SELECT count(*) FROM conversations WHERE id='good'`, 1)
	assertRowCount(t, db, `SELECT count(*) FROM messages WHERE id='m-good'`, 1)
	assertRowCount(t, db, `SELECT count(*) FROM contacts WHERE remote_id='good-contact'`, 1)
}

// assertRowCount runs a SELECT count(*) query and fails the test
// unless it equals want.
func assertRowCount(t *testing.T, db *sql.DB, query string, want int, args ...any) {
	t.Helper()

	var got int
	if err := db.QueryRowContext(t.Context(), query, args...).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("%s = %d, want %d", query, got, want)
	}
}
