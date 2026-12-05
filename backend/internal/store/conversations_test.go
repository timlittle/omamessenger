package store_test

import (
	"errors"
	"maps"
	"strings"
	"testing"

	"github.com/timlittle/omamessenger/backend/internal/domain"
	"github.com/timlittle/omamessenger/backend/internal/store"
)

func TestEnsureConversation_CreatesThenFollowsRemote(t *testing.T) {
	t.Parallel()

	s := openStore(t)
	ctx := t.Context()
	addAccount(t, s, "wa")

	first := domain.Conversation{ID: "chat", AccountID: "wa", RemoteID: "remote", Title: "Old", Members: 2}
	created, isNew, _, err := s.EnsureConversation(ctx, first)
	if err != nil || !isNew || created.Kind != domain.KindDirect || created.Service != domain.ServiceWhatsApp {
		t.Fatalf("first EnsureConversation = %+v, %t, %v", created, isNew, err)
	}

	second := domain.Conversation{AccountID: "wa", RemoteID: "remote", Title: "New", Kind: domain.KindGroup, Members: 12}
	updated, isNew, _, err := s.EnsureConversation(ctx, second)
	if err != nil || isNew || updated.ID != "chat" || updated.Title != "New" ||
		updated.Kind != domain.KindGroup || updated.Members != 12 {
		t.Fatalf("second EnsureConversation = %+v, %t, %v", updated, isNew, err)
	}
}

// TestEnsureConversation_ReportsChangedOnlyWhenSomethingActuallyDiffers
// confirms a connector reporting a conversation already stored under the
// exact same title, kind and member count leaves changed false - and the
// row untouched - while a real difference in any one of them still
// reports changed true, the same way a brand new conversation does.
func TestEnsureConversation_ReportsChangedOnlyWhenSomethingActuallyDiffers(t *testing.T) {
	t.Parallel()

	s := openStore(t)
	ctx := t.Context()
	addAccount(t, s, "wa")

	first := domain.Conversation{AccountID: "wa", RemoteID: "remote", Title: "Chat", Kind: domain.KindDirect, Members: 2}
	created, isNew, changed, err := s.EnsureConversation(ctx, first)
	if err != nil || !isNew || !changed {
		t.Fatalf("first EnsureConversation = %+v, isNew=%t, changed=%t, %v", created, isNew, changed, err)
	}

	repeated, isNew, changed, err := s.EnsureConversation(ctx, first)
	if err != nil || isNew || changed || repeated.Title != "Chat" {
		t.Fatalf("repeated EnsureConversation = %+v, isNew=%t, changed=%t, %v", repeated, isNew, changed, err)
	}

	renamed := first
	renamed.Title = "Renamed"
	updated, isNew, changed, err := s.EnsureConversation(ctx, renamed)
	if err != nil || isNew || !changed || updated.Title != "Renamed" {
		t.Fatalf("renamed EnsureConversation = %+v, isNew=%t, changed=%t, %v", updated, isNew, changed, err)
	}
}

// TestEnsureConversation_KeepsTwoAccountsOfTheSameServiceIndependent proves
// issue #12's premise at the storage layer: two accounts signed in to the
// same service (two WhatsApp numbers, say) are told apart by account id
// alone, not by service, so the same remote id - the same contact
// talking to both - gets its own conversation row under each account,
// and deleting one account's data never touches the other's.
func TestEnsureConversation_KeepsTwoAccountsOfTheSameServiceIndependent(t *testing.T) {
	t.Parallel()

	s := openStore(t)
	ctx := t.Context()
	addAccount(t, s, "wa-one")
	addAccount(t, s, "wa-two")

	first, isNew, _, err := s.EnsureConversation(ctx, domain.Conversation{
		ID: "chat-one", AccountID: "wa-one", RemoteID: "shared-remote", Title: "Shared Contact", Kind: domain.KindDirect,
	})
	if err != nil || !isNew {
		t.Fatalf("first EnsureConversation = %+v, %t, %v", first, isNew, err)
	}

	second, isNew, _, err := s.EnsureConversation(ctx, domain.Conversation{
		ID: "chat-two", AccountID: "wa-two", RemoteID: "shared-remote", Title: "Shared Contact", Kind: domain.KindDirect,
	})
	if err != nil || !isNew {
		t.Fatalf("second EnsureConversation = %+v, %t, %v", second, isNew, err)
	}

	if first.ID == second.ID {
		t.Fatalf("both accounts' conversations shared one row: %+v, %+v", first, second)
	}

	byOne, err := s.ConversationByRemote(ctx, "wa-one", "shared-remote")
	if err != nil || byOne.ID != "chat-one" {
		t.Fatalf("ConversationByRemote(wa-one) = %+v, %v, want chat-one", byOne, err)
	}

	byTwo, err := s.ConversationByRemote(ctx, "wa-two", "shared-remote")
	if err != nil || byTwo.ID != "chat-two" {
		t.Fatalf("ConversationByRemote(wa-two) = %+v, %v, want chat-two", byTwo, err)
	}

	if _, _, err := s.AddMessage(ctx, domain.Message{ID: "m-one", ConversationID: "chat-one", Text: "hi from one", Created: 1}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.AddMessage(ctx, domain.Message{ID: "m-two", ConversationID: "chat-two", Text: "hi from two", Created: 1}); err != nil {
		t.Fatal(err)
	}

	if err := s.DeleteAccount(ctx, "wa-one"); err != nil {
		t.Fatal(err)
	}

	if _, err := s.Conversation(ctx, "chat-one"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("chat-one after deleting its account = %v, want ErrNotFound", err)
	}

	stillThere, err := s.Conversation(ctx, "chat-two")
	if err != nil || stillThere.AccountID != "wa-two" {
		t.Fatalf("chat-two after deleting the other account = %+v, %v, want untouched", stillThere, err)
	}

	messages, _, err := s.Messages(ctx, "chat-two", "", 10)
	if err != nil || len(messages) != 1 || messages[0].ID != "m-two" {
		t.Fatalf("messages for chat-two after deleting the other account = %+v, %v", messages, err)
	}

	accounts, err := s.Accounts(ctx)
	if err != nil || len(accounts) != 1 || accounts[0].ID != "wa-two" {
		t.Fatalf("Accounts after removing wa-one = %+v, %v, want only wa-two", accounts, err)
	}
}

func TestEnsureConversation_RejectsMissingFields(t *testing.T) {
	t.Parallel()

	s := openStore(t)
	huge := strings.Repeat("9", domain.MaxRemoteIDLength+1) + "@s.whatsapp.net"
	for _, c := range []domain.Conversation{
		{RemoteID: "remote", Title: "Title"},
		{AccountID: "wa", Title: "Title"},
		{AccountID: "wa", RemoteID: "remote"},
		{AccountID: "wa", RemoteID: huge, Title: "Title"},
	} {
		if _, _, _, err := s.EnsureConversation(t.Context(), c); !errors.Is(err, store.ErrInvalidConversation) {
			t.Errorf("EnsureConversation(%+v) = %v, want ErrInvalidConversation", c, err)
		}
	}
}

func TestConversation_NotFound(t *testing.T) {
	t.Parallel()

	s := openStore(t)
	if _, err := s.Conversation(t.Context(), "missing"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("Conversation(missing) = %v, want ErrNotFound", err)
	}

	if _, err := s.ConversationByRemote(t.Context(), "wa", "missing"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("ConversationByRemote(missing) = %v, want ErrNotFound", err)
	}
}

func TestMarkRead_ReportsChange(t *testing.T) {
	t.Parallel()

	s, _ := openChatStore(t)
	ctx := t.Context()
	addMessages(t, s, domain.Message{ID: "in", ConversationID: "chat", Text: "one", Created: 1})

	if changed, err := s.MarkRead(ctx, "chat"); err != nil || !changed {
		t.Fatalf("first MarkRead = %t, %v; want true", changed, err)
	}

	if changed, err := s.MarkRead(ctx, "chat"); err != nil || changed {
		t.Fatalf("second MarkRead = %t, %v; want false", changed, err)
	}

	if _, err := s.MarkRead(ctx, "missing"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("MarkRead(missing) = %v, want ErrNotFound", err)
	}
}

func TestSetUnread_TakesTheServicesCount(t *testing.T) {
	t.Parallel()

	s, _ := openChatStore(t)
	ctx := t.Context()
	addMessages(t, s, domain.Message{ID: "in", ConversationID: "chat", Text: "one", Created: 1})

	if changed, err := s.SetUnread(ctx, "chat", 3); err != nil || !changed {
		t.Fatalf("SetUnread(3) = %t, %v; want a change", changed, err)
	}

	if c, _ := s.Conversation(ctx, "chat"); c.Unread != 3 {
		t.Errorf("unread = %d, want 3", c.Unread)
	}

	if changed, err := s.SetUnread(ctx, "chat", 3); err != nil || changed {
		t.Errorf("SetUnread(3) again = %t, %v; want no change", changed, err)
	}

	if _, err := s.SetUnread(ctx, "missing", 0); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("SetUnread(missing) = %v, want ErrNotFound", err)
	}
}

func TestSetArchived_ArchivesAndUnarchives(t *testing.T) {
	t.Parallel()

	s, _ := openChatStore(t)
	ctx := t.Context()

	if err := s.SetArchived(ctx, "chat", true); err != nil {
		t.Fatal(err)
	}

	if c, err := s.Conversation(ctx, "chat"); err != nil || !c.Archived {
		t.Fatalf("Conversation after archive = %+v, %v; want Archived true", c, err)
	}

	if err := s.SetArchived(ctx, "chat", false); err != nil {
		t.Fatal(err)
	}

	if c, err := s.Conversation(ctx, "chat"); err != nil || c.Archived {
		t.Fatalf("Conversation after unarchive = %+v, %v; want Archived false", c, err)
	}

	if err := s.SetArchived(ctx, "missing", true); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("SetArchived(missing) = %v, want ErrNotFound", err)
	}
}

func TestSetHidden_HidesAndUnhides(t *testing.T) {
	t.Parallel()

	s, _ := openChatStore(t)
	ctx := t.Context()

	if err := s.SetHidden(ctx, "chat", true); err != nil {
		t.Fatal(err)
	}

	if c, err := s.Conversation(ctx, "chat"); err != nil || !c.Hidden {
		t.Fatalf("Conversation after hide = %+v, %v; want Hidden true", c, err)
	}

	if err := s.SetHidden(ctx, "chat", false); err != nil {
		t.Fatal(err)
	}

	if c, err := s.Conversation(ctx, "chat"); err != nil || c.Hidden {
		t.Fatalf("Conversation after unhide = %+v, %v; want Hidden false", c, err)
	}

	if err := s.SetHidden(ctx, "missing", true); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("SetHidden(missing) = %v, want ErrNotFound", err)
	}
}

func TestSetBlocked_BlocksAndUnblocks(t *testing.T) {
	t.Parallel()

	s, _ := openChatStore(t)
	ctx := t.Context()

	if err := s.SetBlocked(ctx, "chat", true); err != nil {
		t.Fatal(err)
	}

	if c, err := s.Conversation(ctx, "chat"); err != nil || !c.Blocked {
		t.Fatalf("Conversation after block = %+v, %v; want Blocked true", c, err)
	}

	if err := s.SetBlocked(ctx, "chat", false); err != nil {
		t.Fatal(err)
	}

	if c, err := s.Conversation(ctx, "chat"); err != nil || c.Blocked {
		t.Fatalf("Conversation after unblock = %+v, %v; want Blocked false", c, err)
	}

	if err := s.SetBlocked(ctx, "missing", true); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("SetBlocked(missing) = %v, want ErrNotFound", err)
	}
}

func TestEnsureConversation_NeverTouchesPinnedArchivedOrHidden(t *testing.T) {
	t.Parallel()

	s := openStore(t)
	ctx := t.Context()
	addAccount(t, s, "wa")

	// A fresh conversation starts neither pinned, archived nor hidden,
	// even when a report carries those fields set: only Organized, from a
	// dialog sync, may set pinned or archived, and nothing but SetHidden
	// ever sets hidden. Most reports, such as a live message's own
	// conversation, carry none of them.
	first := domain.Conversation{AccountID: "wa", RemoteID: "remote", Title: "Chat", Pinned: true, Archived: true, Hidden: true}
	created, _, _, err := s.EnsureConversation(ctx, first)
	if err != nil || created.Pinned || created.Archived || created.Hidden {
		t.Fatalf("first EnsureConversation = %+v, %v; want none of pinned, archived or hidden", created, err)
	}

	if err := s.SetPinned(ctx, created.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := s.SetArchived(ctx, created.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := s.SetHidden(ctx, created.ID, true); err != nil {
		t.Fatal(err)
	}

	// A later bare report, such as the title and member count a dialog or
	// a live message always carries, must not unpin, unarchive or unhide
	// it: a connector never reports hidden at all, and a new message
	// arriving in a hidden chat must leave it hidden.
	second := domain.Conversation{AccountID: "wa", RemoteID: "remote", Title: "Renamed", Members: 3}
	updated, _, _, err := s.EnsureConversation(ctx, second)
	if err != nil || !updated.Pinned || !updated.Archived || !updated.Hidden || updated.Title != "Renamed" {
		t.Fatalf("second EnsureConversation = %+v, %v; want pinned, archived and hidden to stand, title updated", updated, err)
	}
}

func TestUnreadTotal_IgnoresMutedConversations(t *testing.T) {
	t.Parallel()

	s, _ := openChatStore(t)
	ctx := t.Context()
	addMessages(t, s, domain.Message{ID: "in", ConversationID: "chat", Text: "one", Created: 1})

	for _, step := range []struct {
		muted bool
		want  int
	}{{true, 0}, {false, 1}} {
		if err := s.SetMuted(ctx, "chat", step.muted); err != nil {
			t.Fatal(err)
		}

		if total, err := s.UnreadTotal(ctx); err != nil || total != step.want {
			t.Errorf("UnreadTotal with muted=%t = %d, %v; want %d", step.muted, total, err, step.want)
		}
	}

	if err := s.SetMuted(ctx, "missing", true); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("SetMuted(missing) = %v, want ErrNotFound", err)
	}
}

func TestUnreadByService_GroupsByServiceAndIgnoresMuted(t *testing.T) {
	t.Parallel()

	s, chat := openChatStore(t)
	ctx := t.Context()
	addMessages(t, s, domain.Message{ID: "in", ConversationID: chat.ID, Text: "one", Created: 1})

	if err := s.UpsertAccount(ctx, domain.Account{ID: "tg", Service: domain.ServiceTelegram, Name: "tg"}); err != nil {
		t.Fatal(err)
	}
	tgChat := addConversation(t, s, "tg", "tg-chat", "TG Chat")
	addMessages(t, s, domain.Message{ID: "tg-in", ConversationID: tgChat.ID, Text: "two", Created: 1})

	want := map[string]int{domain.ServiceWhatsApp: 1, domain.ServiceTelegram: 1}
	if got, err := s.UnreadByService(ctx); err != nil || !maps.Equal(got, want) {
		t.Errorf("UnreadByService = %v, %v; want %v", got, err, want)
	}

	if err := s.SetMuted(ctx, chat.ID, true); err != nil {
		t.Fatal(err)
	}

	want = map[string]int{domain.ServiceTelegram: 1}
	if got, err := s.UnreadByService(ctx); err != nil || !maps.Equal(got, want) {
		t.Errorf("UnreadByService with a muted WhatsApp chat = %v, %v; want %v", got, err, want)
	}
}

// TestSetDisappearingTimer_SetsOrReportsNoChange checks that a chat's
// disappearing-message timer is stored and read back, separately from
// EnsureConversation's own fields, so a connector report that does not
// know the current setting never resets it.
func TestSetDisappearingTimer_SetsOrReportsNoChange(t *testing.T) {
	t.Parallel()

	s := openStore(t)
	ctx := t.Context()
	addAccount(t, s, "wa")

	conv, _, _, err := s.EnsureConversation(ctx, domain.Conversation{AccountID: "wa", RemoteID: "r", Title: "Chat"})
	if err != nil {
		t.Fatal(err)
	}

	changed, err := s.SetDisappearingTimer(ctx, conv.ID, 86400)
	if err != nil || !changed {
		t.Fatalf("SetDisappearingTimer(86400) = %t, %v; want a change", changed, err)
	}

	got, err := s.Conversation(ctx, conv.ID)
	if err != nil || got.DisappearingTimer != 86400 {
		t.Fatalf("Conversation after SetDisappearingTimer = %+v, %v; want 86400", got, err)
	}

	if changed, err := s.SetDisappearingTimer(ctx, conv.ID, 86400); err != nil || changed {
		t.Errorf("SetDisappearingTimer with the same value = %t, %v; want no change", changed, err)
	}

	// Reporting the chat again, without any mention of the timer,
	// must never clear it: a live message's own conversation report
	// never knows the current disappearing setting.
	if _, _, _, err := s.EnsureConversation(ctx, domain.Conversation{AccountID: "wa", RemoteID: "r", Title: "Renamed"}); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Conversation(ctx, conv.ID); err != nil || got.DisappearingTimer != 86400 {
		t.Fatalf("Conversation after an unrelated report = %+v, %v; want the timer untouched", got, err)
	}

	if _, err := s.SetDisappearingTimer(ctx, "missing", 10); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("SetDisappearingTimer(missing) = %v, want ErrNotFound", err)
	}
}

// TestConversation_TreatsAnOutOfRangeStoredDisappearingTimerAsZero
// confirms a value already sitting in disappearing_timer outside
// domain.ValidDisappearingTimer's range - as a pre-upgrade build could
// store, with no check at all - reads back as 0 rather than that
// value, since every other write path validates it and a row can only
// hold one by having slipped in before that existed.
func TestConversation_TreatsAnOutOfRangeStoredDisappearingTimerAsZero(t *testing.T) {
	t.Parallel()

	s := openStore(t)
	ctx := t.Context()
	addAccount(t, s, "wa")

	conv, _, _, err := s.EnsureConversation(ctx, domain.Conversation{AccountID: "wa", RemoteID: "r", Title: "Chat"})
	if err != nil {
		t.Fatal(err)
	}

	// SetDisappearingTimer itself applies no range check: that only
	// ever happened at app.Ingest, the one caller a connector report
	// reaches it through, which is exactly how a pre-upgrade build let
	// an out-of-range value in.
	if _, err := s.SetDisappearingTimer(ctx, conv.ID, domain.MaxDisappearingTimerSeconds+1); err != nil {
		t.Fatal(err)
	}

	got, err := s.Conversation(ctx, conv.ID)
	if err != nil || got.DisappearingTimer != 0 {
		t.Fatalf("Conversation with an out-of-range stored timer = %+v, %v; want 0", got, err)
	}
}
