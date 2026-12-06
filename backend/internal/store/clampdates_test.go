// This test uses package store, not store_test, since it writes raw
// rows a v0.3.7 Signal bug could have left behind, bypassing the
// store's own validated API, the same reason migrate_test.go does.
package store

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"
)

// TestMigrate_ClampsStoredMessageDatesASenderClaimedWereInTheFuture
// confirms the migration that repairs a message a v0.3.7 Signal bug
// let a sender date far into the future: the stored row itself is
// clamped, and the conversation's last_activity and preview are
// recomputed from its own actual newest message - here, one with
// ordinary clock drift of a couple of minutes, well within
// domain.ClampCreated's own tolerance and so never touched itself -
// rather than staying stuck on the forged one forever. A message
// dated further in the past is left untouched.
func TestMigrate_ClampsStoredMessageDatesASenderClaimedWereInTheFuture(t *testing.T) {
	t.Parallel()

	db := openRaw(t, filepath.Join(t.TempDir(), "future-dates.db"))
	if err := migrate(t.Context(), db, migrations[:len(migrations)-1]); err != nil {
		t.Fatal(err)
	}

	insertRawAccountService(t, db, "sig", "signal")
	insertRawConversation(t, db, rawConversation{id: "c1", accountID: "sig", lastActivity: 4102444800000})

	before := time.Now().UnixMilli()
	year2100 := int64(4102444800000) // 2100-01-01T00:00:00Z in Unix milliseconds
	// Dated two minutes ahead of now: inside domain.ClampCreated's own
	// five-minute margin for ordinary clock drift, so the migration
	// leaves it as stored, yet still later than any created value the
	// migration's own clamp of the forged row below can produce.
	driftedFuture := before + 2*60*1000
	insertRawDatedMessage(t, db, datedMessage{id: "forged", conversationID: "c1", text: "from the future", senderName: "Alex", created: year2100})
	insertRawDatedMessage(t, db, datedMessage{id: "real", conversationID: "c1", text: "actually newest", senderName: "Sam", created: driftedFuture, outgoing: true})
	insertRawDatedMessage(t, db, datedMessage{id: "older", conversationID: "c1", text: "older still", senderName: "Alex", created: 1000})

	if err := migrate(t.Context(), db, migrations); err != nil {
		t.Fatal(err)
	}
	after := time.Now().UnixMilli()

	forgedCreated := readRawCreated(t, db, "forged")
	if forgedCreated < before-1000 || forgedCreated >= after {
		t.Errorf("forged message created = %d, want clamped to just before roughly now (%d..%d)", forgedCreated, before, after)
	}

	if got := readRawCreated(t, db, "real"); got != driftedFuture {
		t.Errorf("a message within the ordinary clock-drift margin, created = %d, want left at %d, untouched", got, driftedFuture)
	}

	conv := readRawConversationActivity(t, db, "c1")
	if conv.lastActivity != driftedFuture {
		t.Errorf("conversation last_activity = %d, want %d, the real newest message, not the forged future one", conv.lastActivity, driftedFuture)
	}
	if conv.preview != "actually newest" || conv.previewSender != "Sam" || !conv.previewOut {
		t.Errorf("conversation preview = %q/%q/%v, want it taken from the real newest message", conv.preview, conv.previewSender, conv.previewOut)
	}

	// Idempotent: re-running the repair directly must not move an
	// already-clamped row, or recompute the preview away from the
	// conversation's own real newest message, again.
	tx, err := db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := clampStoredMessageDates(t.Context(), tx); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	if got := readRawCreated(t, db, "real"); got != driftedFuture {
		t.Errorf("re-running the repair changed the drifted message's created: %d, want %d", got, driftedFuture)
	}
	again := readRawConversationActivity(t, db, "c1")
	if again.lastActivity != driftedFuture || again.preview != "actually newest" {
		t.Errorf("re-running the repair changed the recomputed preview/activity: %+v", again)
	}
}

// TestMigrate_ClampsNegativeStoredMessageDates confirms a corrupt,
// negative created is raised to 0 rather than left to sort as the
// newest message of all under "created DESC".
func TestMigrate_ClampsNegativeStoredMessageDates(t *testing.T) {
	t.Parallel()

	db := openRaw(t, filepath.Join(t.TempDir(), "negative-dates.db"))
	if err := migrate(t.Context(), db, migrations[:len(migrations)-1]); err != nil {
		t.Fatal(err)
	}

	insertRawAccountService(t, db, "sig", "signal")
	insertRawConversation(t, db, rawConversation{id: "c1", accountID: "sig"})
	insertRawDatedMessage(t, db, datedMessage{id: "corrupt", conversationID: "c1", text: "corrupt", senderName: "Alex", created: -500})

	if err := migrate(t.Context(), db, migrations); err != nil {
		t.Fatal(err)
	}

	if got := readRawCreated(t, db, "corrupt"); got != 0 {
		t.Errorf("negative created = %d, want clamped up to 0", got)
	}
}

// TestMigrate_ClampsAConversationsOwnActivityWhenItHasNoMessages
// confirms a conversation whose last_activity was itself set from a
// forged future message that no longer exists (deleted, say) is
// clamped in place rather than left pointing at the future forever.
func TestMigrate_ClampsAConversationsOwnActivityWhenItHasNoMessages(t *testing.T) {
	t.Parallel()

	db := openRaw(t, filepath.Join(t.TempDir(), "empty-conversation.db"))
	if err := migrate(t.Context(), db, migrations[:len(migrations)-1]); err != nil {
		t.Fatal(err)
	}

	insertRawAccountService(t, db, "sig", "signal")
	insertRawConversation(t, db, rawConversation{id: "empty", accountID: "sig", lastActivity: 4102444800000})
	insertRawConversation(t, db, rawConversation{id: "ordinary", accountID: "sig", lastActivity: 1500})

	before := time.Now().UnixMilli()
	if err := migrate(t.Context(), db, migrations); err != nil {
		t.Fatal(err)
	}

	if got := readRawConversationActivity(t, db, "empty").lastActivity; got < before-1000 || got >= before+60000 {
		t.Errorf("empty conversation's last_activity = %d, want clamped to roughly now (%d)", got, before)
	}
	if got := readRawConversationActivity(t, db, "ordinary").lastActivity; got != 1500 {
		t.Errorf("an ordinary conversation's last_activity = %d, want left at 1500, untouched", got)
	}
}

// TestScanConversationWith_ClampsLastActivityOnRead confirms reading
// a conversation clamps an already-stored, sender-dated-into-the-future
// last_activity too, as defence in depth behind the migration above
// for a row some other path ever manages to leave unrepaired.
func TestScanConversationWith_ClampsLastActivityOnRead(t *testing.T) {
	t.Parallel()

	db := openRaw(t, filepath.Join(t.TempDir(), "read-side-clamp.db"))
	if err := migrate(t.Context(), db, migrations); err != nil {
		t.Fatal(err)
	}

	insertRawAccountService(t, db, "sig", "signal")
	insertRawConversation(t, db, rawConversation{id: "c1", accountID: "sig", lastActivity: 1000})
	setRawLastActivity(t, db, "c1", 4102444800000)

	s := &Store{db: db}
	before := time.Now().UnixMilli()
	got, err := s.Conversation(t.Context(), "c1")
	if err != nil {
		t.Fatal(err)
	}
	after := time.Now().UnixMilli()

	if got.LastActivity < before || got.LastActivity > after {
		t.Errorf("Conversation.LastActivity = %d, want clamped to roughly now (%d..%d)", got.LastActivity, before, after)
	}
}

// datedMessage is one row insertRawDatedMessage writes directly, with
// its own created time and preview-relevant fields, the shape a
// message bypassing the store's own AddMessage can take.
type datedMessage struct {
	id, conversationID, text, senderName string
	created                              int64
	outgoing                             bool
}

// insertRawDatedMessage inserts a minimal message row from m,
// bypassing the store's own API so a test can plant an already
// out-of-range created value directly.
func insertRawDatedMessage(t *testing.T, db *sql.DB, m datedMessage) {
	t.Helper()

	_, err := db.ExecContext(t.Context(), `INSERT INTO messages(id,conversation_id,sender_name,text,outgoing,status,created)
		VALUES(?,?,?,?,?,'received',?)`, m.id, m.conversationID, m.senderName, m.text, m.outgoing, m.created)
	if err != nil {
		t.Fatal(err)
	}
}

// readRawCreated reads one message's stored created column directly.
func readRawCreated(t *testing.T, db *sql.DB, id string) int64 {
	t.Helper()

	var created int64
	if err := db.QueryRowContext(t.Context(), `SELECT created FROM messages WHERE id=?`, id).Scan(&created); err != nil {
		t.Fatal(err)
	}

	return created
}

// setRawLastActivity writes a conversation's last_activity column
// directly, for a test that must plant a value stored before this
// migration or scanConversationWith's own read-side clamp existed.
func setRawLastActivity(t *testing.T, db *sql.DB, id string, lastActivity int64) {
	t.Helper()

	if _, err := db.ExecContext(t.Context(), `UPDATE conversations SET last_activity=? WHERE id=?`, lastActivity, id); err != nil {
		t.Fatal(err)
	}
}

// rawConversationActivity is one conversation's stored last_activity
// and preview fields, read directly by readRawConversationActivity.
type rawConversationActivity struct {
	lastActivity           int64
	preview, previewSender string
	previewOut             bool
}

// readRawConversationActivity reads one conversation's stored
// last_activity, preview, preview_sender and preview_out directly.
func readRawConversationActivity(t *testing.T, db *sql.DB, id string) rawConversationActivity {
	t.Helper()

	var c rawConversationActivity
	err := db.QueryRowContext(t.Context(), `SELECT last_activity, preview, preview_sender, preview_out
		FROM conversations WHERE id=?`, id).Scan(&c.lastActivity, &c.preview, &c.previewSender, &c.previewOut)
	if err != nil {
		t.Fatal(err)
	}

	return c
}
