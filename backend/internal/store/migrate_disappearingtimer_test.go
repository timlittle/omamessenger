// This test uses package store, not store_test, because it drives
// migrate directly, the same reason migrate_test.go does.
package store

import (
	"database/sql"
	"path/filepath"
	"testing"
)

// TestMigrate_ClearsGroupDisappearingTimersForgedBeforeValidation
// confirms the migration that resets disappearing_timer on a WhatsApp
// or Signal group: v0.3.7 accepted any group member's reported timer
// with no range check, so a forged value could already be sitting in
// the column. Telegram group members have no such forgery path, so a
// Telegram group's timer is left alone, as is any direct chat's.
func TestMigrate_ClearsGroupDisappearingTimersForgedBeforeValidation(t *testing.T) {
	t.Parallel()

	db := openRaw(t, filepath.Join(t.TempDir(), "forged-timers.db"))
	if err := migrate(t.Context(), db, migrations[:len(migrations)-1]); err != nil {
		t.Fatal(err)
	}

	insertRawAccountService(t, db, "wa", "whatsapp")
	insertRawAccountService(t, db, "sig", "signal")
	insertRawAccountService(t, db, "tg", "telegram")

	insertRawConversation(t, db, rawConversation{id: "wa-group", accountID: "wa", kind: "group"})
	insertRawConversation(t, db, rawConversation{id: "sig-group", accountID: "sig", kind: "group"})
	insertRawConversation(t, db, rawConversation{id: "tg-group", accountID: "tg", kind: "group"})
	insertRawConversation(t, db, rawConversation{id: "wa-direct", accountID: "wa", kind: "direct"})
	setRawDisappearingTimer(t, db, "wa-group", 86400)
	setRawDisappearingTimer(t, db, "sig-group", 604800)
	setRawDisappearingTimer(t, db, "tg-group", 86400)
	setRawDisappearingTimer(t, db, "wa-direct", 86400)

	if err := migrate(t.Context(), db, migrations); err != nil {
		t.Fatal(err)
	}

	if got := readRawDisappearingTimer(t, db, "wa-group"); got != 0 {
		t.Errorf("wa-group disappearing_timer = %d, want 0", got)
	}
	if got := readRawDisappearingTimer(t, db, "sig-group"); got != 0 {
		t.Errorf("sig-group disappearing_timer = %d, want 0", got)
	}
	if got := readRawDisappearingTimer(t, db, "tg-group"); got != 86400 {
		t.Errorf("tg-group disappearing_timer = %d, want 86400 kept: Telegram groups had no forgery path", got)
	}
	if got := readRawDisappearingTimer(t, db, "wa-direct"); got != 86400 {
		t.Errorf("wa-direct disappearing_timer = %d, want 86400 kept: not a group", got)
	}
}

// setRawDisappearingTimer writes a conversation's disappearing_timer
// column directly, for a test that must plant a value stored before
// the column was validated or reset.
func setRawDisappearingTimer(t *testing.T, db *sql.DB, id string, seconds int64) {
	t.Helper()

	if _, err := db.ExecContext(t.Context(), `UPDATE conversations SET disappearing_timer=? WHERE id=?`, seconds, id); err != nil {
		t.Fatal(err)
	}
}

// readRawDisappearingTimer reads one conversation's stored
// disappearing_timer directly.
func readRawDisappearingTimer(t *testing.T, db *sql.DB, id string) int64 {
	t.Helper()

	var seconds int64
	if err := db.QueryRowContext(t.Context(), `SELECT disappearing_timer FROM conversations WHERE id=?`, id).Scan(&seconds); err != nil {
		t.Fatal(err)
	}

	return seconds
}
