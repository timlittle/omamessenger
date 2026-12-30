package store_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/timlittle/omamessenger/backend/internal/domain"
	"github.com/timlittle/omamessenger/backend/internal/store"
)

func TestOpen_CreatesPrivateFilesAndReopens(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "private", "messages.db")
	s, err := store.Open(t.Context(), path, nil)
	if err != nil {
		t.Fatal(err)
	}

	account := domain.Account{ID: "local", Service: domain.ServiceWhatsApp, Name: "Local"}
	if err := s.UpsertAccount(t.Context(), account); err != nil {
		t.Fatal(err)
	}

	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	assertMode(t, filepath.Dir(path), 0o700)
	assertMode(t, path, 0o600)

	s, err = store.Open(t.Context(), path, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	got, err := s.Account(t.Context(), "local")
	if err != nil || got.Name != "Local" {
		t.Fatalf("reopened Account = %+v, %v", got, err)
	}
}

// TestOpen_TightensLooseDataDirectory confirms Open secures a data
// directory that already exists looser than 0700 - a cold install's own
// installer can leave it at the default mode before this change - and
// reports the change through the logger it is given, without naming the
// path (see scripts/install-helper.sh for the installer's own half of
// this fix).
func TestOpen_TightensLooseDataDirectory(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "messages.db")

	logger := &fakeLogger{}
	s, err := store.Open(t.Context(), path, logger)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	assertMode(t, dir, 0o700)

	if len(logger.lines) != 1 {
		t.Fatalf("logged %v, want exactly one line", logger.lines)
	}
	if strings.Contains(logger.lines[0], dir) {
		t.Errorf("logged line named the path: %q", logger.lines[0])
	}
}

func TestOpen_RejectsUnusablePaths(t *testing.T) {
	t.Parallel()

	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := store.Open(t.Context(), filepath.Join(file, "messages.db"), nil); err == nil {
		t.Error("Open under a regular file succeeded")
	}

	if os.Geteuid() == 0 {
		return // root ignores directory permissions
	}

	readOnly := filepath.Join(t.TempDir(), "ro")
	if err := os.Mkdir(readOnly, 0o500); err != nil {
		t.Fatal(err)
	}

	if _, err := store.Open(t.Context(), filepath.Join(readOnly, "messages.db"), nil); err == nil {
		t.Error("Open in a read-only directory succeeded")
	}
}

// TestStore_ReportsDatabaseErrors checks that a storage failure reaches the
// caller as an error, and is never swallowed or mistaken for not found.
func TestStore_ReportsDatabaseErrors(t *testing.T) {
	t.Parallel()

	s, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "messages.db"), nil)
	if err != nil {
		t.Fatal(err)
	}

	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	for name, call := range storeCalls(t, s) {
		if err := call(); err == nil || errors.Is(err, domain.ErrNotFound) {
			t.Errorf("%s on a closed database = %v, want a storage error", name, err)
		}
	}
}

// storeCalls invokes every Store method with valid-looking arguments.
func storeCalls(t *testing.T, s *store.Store) map[string]func() error {
	ctx := t.Context()
	account := domain.Account{ID: "wa", Service: domain.ServiceWhatsApp, Name: "Personal"}
	contact := domain.Contact{AccountID: "wa", RemoteID: "r", Name: "N"}
	conversation := domain.Conversation{AccountID: "wa", RemoteID: "r", Title: "Chat"}
	message := domain.Message{ConversationID: "c", Text: "hi"}
	remote := domain.Message{ConversationID: "c", RemoteID: "remote", Text: "hi"}

	return map[string]func() error{
		"UpsertAccount":        func() error { return s.UpsertAccount(ctx, account) },
		"DeleteAccount":        func() error { return s.DeleteAccount(ctx, "wa") },
		"SetAccountStatus":     func() error { _, err := s.SetAccountStatus(ctx, "wa", "connected", ""); return err },
		"Account":              func() error { _, err := s.Account(ctx, "wa"); return err },
		"Accounts":             func() error { _, err := s.Accounts(ctx); return err },
		"UpsertContact":        func() error { return s.UpsertContact(ctx, contact) },
		"Contact":              func() error { _, err := s.Contact(ctx, "wa", "r"); return err },
		"Contacts":             func() error { _, err := s.Contacts(ctx, "wa", ""); return err },
		"EnsureConversation":   func() error { _, _, _, err := s.EnsureConversation(ctx, conversation); return err },
		"Conversation":         func() error { _, err := s.Conversation(ctx, "c"); return err },
		"ConversationByRemote": func() error { _, err := s.ConversationByRemote(ctx, "wa", "r"); return err },
		"Conversations":        func() error { _, _, err := s.Conversations(ctx, "q"); return err },
		"MarkRead":             func() error { _, err := s.MarkRead(ctx, "c"); return err },
		"SetMuted":             func() error { return s.SetMuted(ctx, "c", true) },
		"SetPinned":            func() error { return s.SetPinned(ctx, "c", true) },
		"SetArchived":          func() error { return s.SetArchived(ctx, "c", true) },
		"SetOrganized":         func() error { _, err := s.SetOrganized(ctx, "c", true, true); return err },
		"SetDisappearingTimer": func() error { _, err := s.SetDisappearingTimer(ctx, "c", 10); return err },
		"UnreadTotal":          func() error { _, err := s.UnreadTotal(ctx); return err },
		"UnreadByService":      func() error { _, err := s.UnreadByService(ctx); return err },
		"AddMessage":           func() error { _, _, err := s.AddMessage(ctx, message); return err },
		"AddMessage remote":    func() error { _, _, err := s.AddMessage(ctx, remote); return err },
		"Message":              func() error { _, err := s.Message(ctx, "m"); return err },
		"MessageByRemote":      func() error { _, err := s.MessageByRemote(ctx, "c", "remote"); return err },
		"SetMessageRemoteID":   func() error { return s.SetMessageRemoteID(ctx, "m", "remote") },
		"UpdateMessageStatus":  func() error { _, _, err := s.UpdateMessageStatus(ctx, "m", domain.StatusSent); return err },
		"Messages":             func() error { _, _, err := s.Messages(ctx, "c", "", 10); return err },
		"Messages before":      func() error { _, _, err := s.Messages(ctx, "c", "m", 10); return err },
		"OldestRemoteID":       func() error { _, err := s.OldestRemoteID(ctx, "c"); return err },
		"EditMessage": func() error {
			_, _, err := s.EditMessage(ctx, "c", "remote", store.MessageEdit{Text: "hi"})
			return err
		},
		"SetReactions":         func() error { _, _, _, err := s.SetReactions(ctx, "c", "remote", nil); return err },
		"SetPoll":              func() error { _, _, _, err := s.SetPoll(ctx, "c", "remote", domain.Poll{}); return err },
		"DeleteMessages":       func() error { _, err := s.DeleteMessages(ctx, "wa", []string{"r"}, []string{"remote"}); return err },
		"DeleteMessagesByID":   func() error { _, err := s.DeleteMessagesByID(ctx, []string{"m"}); return err },
		"ScheduleMessageRetry": func() error { return s.ScheduleMessageRetry(ctx, "m", 1, 1, 1) },
		"StopMessageRetry":     func() error { return s.StopMessageRetry(ctx, "m") },
		"ClearMessageRetry":    func() error { return s.ClearMessageRetry(ctx, "m") },
		"PendingRetries":       func() error { _, err := s.PendingRetries(ctx); return err },
		"MessageExists":        func() error { _, err := s.MessageExists(ctx, "m"); return err },
		"FailedAttachmentCount": func() error {
			_, err := s.FailedAttachmentCount(ctx)
			return err
		},
		"RefreshSenderName": func() error { _, err := s.RefreshSenderName(ctx, "wa", "r", "Name"); return err },
		"AddScheduledMessage": func() error {
			_, err := s.AddScheduledMessage(ctx, domain.ScheduledMessage{ConversationID: "c", Text: "hi", SendAt: 1})
			return err
		},
		"ScheduledMessages":      func() error { _, err := s.ScheduledMessages(ctx); return err },
		"UpdateScheduledMessage": func() error { _, err := s.UpdateScheduledMessage(ctx, "sm", "hi", 1); return err },
		"CancelScheduledMessage": func() error { return s.CancelScheduledMessage(ctx, "sm") },
		"ClaimScheduledMessage":  func() error { _, _, err := s.ClaimScheduledMessage(ctx, "sm", 1); return err },
	}
}

// assertMode fails the test unless path has exactly the given permissions.
func assertMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}

	if got := info.Mode().Perm(); got != want {
		t.Errorf("permissions of %s = %04o, want %04o", path, got, want)
	}
}
