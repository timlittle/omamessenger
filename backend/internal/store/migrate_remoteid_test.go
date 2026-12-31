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
	// This cleanup is fourth-from-last, followed by its own byte-counting,
	// NUL-aware follow-up (see
	// TestMigrate_RemovesRemoteIDsOversizedInBytesOrHoldingANUL), the
	// future message-date clamp and the old WhatsApp quote cleanup; stop
	// four short so the pre-fix rows below are still present for it to find.
	if err := migrate(t.Context(), db, migrations[:len(migrations)-4]); err != nil {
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

// TestMigrate_RemovesRemoteIDsOversizedInBytesOrHoldingANUL confirms
// the follow-up migration that measures a remote id by byte length
// (see docs/decisions.md): a NUL-led id that the earlier,
// character-counting cleanup above could not see at all (SQLite's
// length() on TEXT stops at the first NUL), a multi-byte id whose
// character count sits at the cap but whose byte count runs well past
// it, and a short id that merely contains a NUL, are each removed;
// a message's own remote_id and sender_id are checked the same way,
// independent of their conversation's; an ordinary, short, NUL-free
// id is left alone throughout.
func TestMigrate_RemovesRemoteIDsOversizedInBytesOrHoldingANUL(t *testing.T) {
	t.Parallel()

	db := openRaw(t, filepath.Join(t.TempDir(), "oversized-remote-id-bytes.db"))
	// Stop two short of the full set, so only this migration runs below,
	// over rows the earlier, character-counting cleanup already ran
	// against and left alone; the future message-date clamp appended
	// after it stays out of the way.
	if err := migrate(t.Context(), db, migrations[:len(migrations)-3]); err != nil {
		t.Fatal(err)
	}

	insertRawAccount(t, db, "wa")
	nulLed := "\x00" + strings.Repeat("9", 1000)
	multibyte := strings.Repeat("é", domain.MaxRemoteIDLength) // 64 characters, 128 bytes
	nulShort := "ab\x00cd"

	for _, stmt := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO conversations(id,account_id,remote_id,kind,title) VALUES('good','wa','good-remote','direct','Good')`, nil},
		{`INSERT INTO conversations(id,account_id,remote_id,kind,title) VALUES('nul-led','wa',?,'direct','NUL-led')`, []any{nulLed}},
		{`INSERT INTO conversations(id,account_id,remote_id,kind,title) VALUES('multibyte','wa',?,'direct','Multibyte')`, []any{multibyte}},
		{`INSERT INTO conversations(id,account_id,remote_id,kind,title) VALUES('nul-short','wa',?,'direct','NUL-short')`, []any{nulShort}},
		{`INSERT INTO messages(id,conversation_id,text,outgoing,status,created) VALUES('m-good','good','hi',0,'received',1)`, nil},
		{`INSERT INTO messages(id,conversation_id,remote_id,sender_id,text,outgoing,status,created) VALUES('m-bad-remote','good',?,'alice','hi',0,'received',2)`, []any{nulLed}},
		{`INSERT INTO messages(id,conversation_id,remote_id,sender_id,text,outgoing,status,created) VALUES('m-bad-sender','good','r3',?,'hi',0,'received',3)`, []any{multibyte}},
		{`INSERT INTO contacts(account_id,remote_id,name) VALUES('wa','good-contact','Good')`, nil},
		{`INSERT INTO contacts(account_id,remote_id,name) VALUES('wa',?,'NUL-led')`, []any{nulLed}},
		{`INSERT INTO contacts(account_id,remote_id,name) VALUES('wa',?,'Multibyte')`, []any{multibyte}},
	} {
		if _, err := db.ExecContext(t.Context(), stmt.sql, stmt.args...); err != nil {
			t.Fatal(err)
		}
	}

	if err := migrate(t.Context(), db, migrations); err != nil {
		t.Fatal(err)
	}

	assertRowCount(t, db, `SELECT count(*) FROM conversations WHERE id IN ('nul-led','multibyte','nul-short')`, 0)
	assertRowCount(t, db, `SELECT count(*) FROM contacts WHERE remote_id IN (?,?)`, 0, nulLed, multibyte)
	assertRowCount(t, db, `SELECT count(*) FROM messages WHERE id IN ('m-bad-remote','m-bad-sender')`, 0)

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
