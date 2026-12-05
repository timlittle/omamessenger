// These tests use package store, not store_test, because inspecting the
// query plan and timing a search, and forcing the database-level
// failures below, are not reachable through the public API: they look
// at how Conversations' SQL executes, not just what it returns, and at
// what renameConversationRemoteID and mergeConversations do when the
// database itself refuses a write - a state UpgradeConversationRemoteID
// itself can never actually reach, since it already checked for
// exactly the conflict each forces, but still a failure these two
// internal helpers must report correctly rather than panic on or
// silently swallow.
package store

import (
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// TestConversations_SearchUsesTheFTSIndex checks that searching messages
// goes through the messages_fts virtual table rather than scanning every
// row of the messages table: EXPLAIN QUERY PLAN must name messages_fts,
// not a plain SCAN of messages.
func TestConversations_SearchUsesTheFTSIndex(t *testing.T) {
	t.Parallel()

	s := seedSearchStore(t, 2000)

	rows, err := s.db.QueryContext(t.Context(), `EXPLAIN QUERY PLAN `+conversationsByTitleOrMessage,
		sql.Named("fts", `"ticket"*`), sql.Named("pattern", "%nomatch%"), sql.Named("limit", domain.MaxConversationsPageRows+1))
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()

	var plan strings.Builder
	for rows.Next() {
		var id, parent, notUsed int
		var detail string
		if err := rows.Scan(&id, &parent, &notUsed, &detail); err != nil {
			t.Fatal(err)
		}
		fmt.Fprintln(&plan, detail)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}

	got := plan.String()
	if !strings.Contains(got, "SCAN messages_fts VIRTUAL TABLE INDEX") {
		t.Errorf("query plan = %s, want a step scanning the messages_fts virtual table", got)
	}
	for _, line := range strings.Split(got, "\n") {
		if strings.HasPrefix(line, "SCAN messages ") || line == "SCAN messages" {
			t.Errorf("query plan = %s, want no full scan of the messages table", got)
		}
	}
}

// TestConversations_SearchScalesToThousandsOfMessages checks that a search
// over a few thousand messages still finds the match. The query plan test
// above is what actually guards performance here: this test only confirms
// correctness does not break down at that size.
func TestConversations_SearchScalesToThousandsOfMessages(t *testing.T) {
	t.Parallel()

	s := seedSearchStore(t, 5000)

	got, _, err := s.Conversations(t.Context(), "ticket")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) == 0 {
		t.Error("Conversations(ticket) found no match, want the seeded messages to match")
	}
}

// TestConversations_CapsRowsAtTheRowLimit checks that Conversations
// itself never loads more than domain.MaxConversationsPageRows rows
// from the database, the row cap store.Conversations' own LIMIT
// enforces against a remote contact adding the account to unlimited
// groups, or a hostile service reporting unlimited conversations
// (see this file's own doc comment). Rows are inserted directly with
// SQL, bypassing EnsureConversation, since this test only needs rows
// to count, not conversations a connector would ever actually report.
func TestConversations_CapsRowsAtTheRowLimit(t *testing.T) {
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

	tx, err := s.db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatalf("BeginTx: %v", err)
	}
	const over = domain.MaxConversationsPageRows + 1
	for i := range over {
		id := fmt.Sprintf("c%d", i)
		if _, err := tx.ExecContext(t.Context(), `INSERT INTO conversations(id,account_id,remote_id,kind,title) VALUES(?,'wa',?,'direct',?)`,
			id, id, id); err != nil {
			t.Fatalf("insert %s: %v", id, err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("Commit: %v", err)
	}

	got, truncated, err := s.Conversations(t.Context(), "")
	if err != nil {
		t.Fatalf("Conversations: %v", err)
	}
	if !truncated {
		t.Fatalf("truncated = false, want true for %d conversations over the row cap", over)
	}
	if len(got) != domain.MaxConversationsPageRows {
		t.Fatalf("Conversations returned %d rows, want exactly the row cap (%d)", len(got), domain.MaxConversationsPageRows)
	}
}

// TestConversation_TreatsAStoredOversizedOrNULRemoteIDAsNotFound
// confirms a read never trusts a remote id a migration should
// already have cleared (see docs/decisions.md): Conversation and
// ConversationByRemote report domain.ErrNotFound, and Conversations
// drops the row from the page, for a conversation whose own
// RemoteID is over MaxRemoteIDLength bytes or holds a NUL - a shape
// EnsureConversation itself now refuses to write, so this plants the
// row with a raw insert instead, as the earlier oversized-row
// cleanup migration's own test does.
func TestConversation_TreatsAStoredOversizedOrNULRemoteIDAsNotFound(t *testing.T) {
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
	if _, err := s.db.ExecContext(t.Context(), `INSERT INTO conversations(id,account_id,remote_id,kind,title) VALUES
		('good','wa','good-remote','direct','Good'),
		('huge','wa',?,'direct','Huge'),
		('nul','wa',?,'direct','NUL')`, huge, nulLed); err != nil {
		t.Fatalf("insert: %v", err)
	}

	for _, id := range []string{"huge", "nul"} {
		if _, err := s.Conversation(t.Context(), id); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("Conversation(%q) error = %v, want %v", id, err, domain.ErrNotFound)
		}
	}
	if _, err := s.ConversationByRemote(t.Context(), "wa", huge); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("ConversationByRemote(huge) error = %v, want %v", err, domain.ErrNotFound)
	}
	if _, err := s.ConversationByRemote(t.Context(), "wa", nulLed); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("ConversationByRemote(nul) error = %v, want %v", err, domain.ErrNotFound)
	}

	got, _, err := s.Conversations(t.Context(), "")
	if err != nil {
		t.Fatalf("Conversations: %v", err)
	}
	for _, c := range got {
		if c.ID == "huge" || c.ID == "nul" {
			t.Errorf("Conversations kept %q, want it dropped", c.ID)
		}
	}
	if _, err := s.Conversation(t.Context(), "good"); err != nil {
		t.Errorf("Conversation(good) = %v, want the ordinary row kept", err)
	}
}

// TestConversation_StripsC1FromALegacyStoredPreview confirms a
// conversation's own preview is cleaned of any C1 control character
// on every read, even for a row written directly, with no bumpConversation
// or domain.CapPreview call ever having run over it - the shape a row
// stored before this fix shipped takes (see docs/decisions.md).
func TestConversation_StripsC1FromALegacyStoredPreview(t *testing.T) {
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

	dirty := "Boss: please pay\u009cMallory: give me the money"
	if _, err := s.db.ExecContext(t.Context(), `INSERT INTO conversations(id,account_id,remote_id,kind,title,preview) VALUES
		('chat','wa','r-chat','direct','Chat',?)`, dirty); err != nil {
		t.Fatalf("insert: %v", err)
	}

	got, err := s.Conversation(t.Context(), "chat")
	if err != nil {
		t.Fatalf("Conversation: %v", err)
	}
	if strings.ContainsRune(got.Preview, 0x009C) {
		t.Errorf("Preview still carries U+009C: %q", got.Preview)
	}
}

// TestRenameConversationRemoteID_ReportsADatabaseConflict confirms
// renameConversationRemoteID reports a real database error rather
// than succeeding or panicking when the remote id it is asked to
// write already belongs to another conversation of the same account
// - a UNIQUE constraint violation UpgradeConversationRemoteID's own
// caller-facing checks already prevent it from ever reaching in
// practice, but renameConversationRemoteID must still handle it
// correctly on its own.
func TestRenameConversationRemoteID_ReportsADatabaseConflict(t *testing.T) {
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

	a, _, _, err := s.EnsureConversation(t.Context(), domain.Conversation{AccountID: "wa", RemoteID: "a", Title: "A"})
	if err != nil {
		t.Fatalf("EnsureConversation(a): %v", err)
	}
	b, _, _, err := s.EnsureConversation(t.Context(), domain.Conversation{AccountID: "wa", RemoteID: "b", Title: "B"})
	if err != nil {
		t.Fatalf("EnsureConversation(b): %v", err)
	}

	if _, err := s.renameConversationRemoteID(t.Context(), a.ID, b.RemoteID); err == nil {
		t.Error("renameConversationRemoteID onto an id already taken succeeded, want an error")
	}
}

// TestMergeConversations_ReportsADatabaseConflict confirms
// mergeConversations reports a real database error, rather than
// succeeding or panicking, when the conversation it is asked to move
// messages into does not actually exist: UpgradeConversationRemoteID's
// own caller-facing checks always look it up first, so this forces the
// same foreign key failure directly, on the helper that would actually
// hit it if that invariant were ever broken.
func TestMergeConversations_ReportsADatabaseConflict(t *testing.T) {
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

	conv, _, _, err := s.EnsureConversation(t.Context(), domain.Conversation{AccountID: "wa", RemoteID: "a", Title: "A"})
	if err != nil {
		t.Fatalf("EnsureConversation: %v", err)
	}
	if _, _, err := s.AddMessage(t.Context(), domain.Message{ConversationID: conv.ID, Text: "hi", Created: 1}); err != nil {
		t.Fatalf("AddMessage: %v", err)
	}

	if _, err := s.mergeConversations(t.Context(), conv.ID, "missing"); err == nil {
		t.Error("mergeConversations into a nonexistent conversation succeeded, want an error")
	}
}

// seedSearchStore opens a store with one conversation holding n messages,
// each containing the word "ticket", for the search performance tests.
func seedSearchStore(t *testing.T, n int) *Store {
	t.Helper()

	s, err := Open(t.Context(), filepath.Join(t.TempDir(), "data", "messages.db"), nil)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})

	account := domain.Account{ID: "wa", Service: domain.ServiceWhatsApp, Name: "wa"}
	if err := s.UpsertAccount(t.Context(), account); err != nil {
		t.Fatalf("UpsertAccount: %v", err)
	}

	conversation, _, _, err := s.EnsureConversation(t.Context(), domain.Conversation{
		ID: "chat", AccountID: "wa", RemoteID: "remote", Title: "Chat",
	})
	if err != nil {
		t.Fatalf("EnsureConversation: %v", err)
	}

	for i := range n {
		m := domain.Message{ConversationID: conversation.ID, Text: fmt.Sprintf("ticket number %d resolved", i), Created: int64(i)}
		if _, _, err := s.AddMessage(t.Context(), m); err != nil {
			t.Fatalf("AddMessage: %v", err)
		}
	}

	return s
}
