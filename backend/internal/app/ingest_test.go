package app_test

import (
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/timlittle/omamessenger/backend/internal/app"
	"github.com/timlittle/omamessenger/backend/internal/app/policy"
	"github.com/timlittle/omamessenger/backend/internal/domain"
)

func TestIncoming_StoresPublishesAndNotifies(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	chat := f.conversation(t, "chat", "Alex", domain.KindDirect)
	f.commands.ApplySettings(withDetail(app.DefaultSettings(), policy.DetailNameAndMessage))

	f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming("in-1", "First"))

	want := []string{app.EventMessageAdded, app.EventConversationUpdated, app.EventUnreadChanged, app.EventNotificationSound}
	if got := f.published.take(); !slices.Equal(got, want) {
		t.Errorf("events = %v, want %v", got, want)
	}

	if got := f.notifier.all(); !slices.Equal(got, []string{"Alex: First"}) {
		t.Errorf("notifications = %v", got)
	}

	// A duplicate changes nothing.
	f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming("in-1", "again"))
	if len(f.published.take()) != 0 || len(f.notifier.all()) != 1 {
		t.Error("duplicate message published or notified")
	}
}

func TestIncoming_KeepsAPinnedChatPinned(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	chat := f.conversation(t, "chat", "Alex", domain.KindDirect)

	if _, err := f.commands.SetPinned(ctx, chat.ID, true); err != nil {
		t.Fatal(err)
	}

	// A connector reports the conversation again before an incoming
	// message, as Telegram's live update handling does; the report
	// carries neither field set, the way one built fresh from a peer
	// always does.
	f.ingest.Conversation(ctx, domain.Conversation{
		AccountID: "wa", RemoteID: chat.RemoteID, Kind: domain.KindDirect, Title: "Alex",
	})
	f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming("in-1", "First"))

	if got, err := f.store.Conversation(ctx, chat.ID); err != nil || !got.Pinned {
		t.Errorf("Conversation after Incoming = %+v, %v; want Pinned true", got, err)
	}
}

// TestSenderName_RefreshesTheConversationThatChangedItPublishesOnlyThat
// confirms a connector correcting a sender's name once it resolves
// re-publishes the conversation whose preview that changes, and
// leaves one whose preview already names someone else untouched.
func TestSenderName_RefreshesTheConversationThatChangedItPublishesOnlyThat(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	group := f.conversation(t, "group", "Weekend plans", domain.KindGroup)
	other := f.conversation(t, "other", "Different chat", domain.KindDirect)

	f.ingest.Incoming(ctx, "wa", group.RemoteID, incoming("in-1", "Thanks"))
	f.ingest.Incoming(ctx, "wa", other.RemoteID, domain.Message{RemoteID: "in-2", SenderID: "sam", SenderName: "Sam", Text: "hi", Created: 1})
	f.published.take()

	f.ingest.SenderName(ctx, "wa", "alex", "Alex Chen")

	if got := f.published.take(); !slices.Equal(got, []string{app.EventConversationUpdated}) {
		t.Errorf("events = %v, want exactly one conversation update", got)
	}

	updated, err := f.store.Conversation(ctx, group.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.PreviewSender != "Alex Chen" {
		t.Errorf("group preview sender = %q, want %q", updated.PreviewSender, "Alex Chen")
	}

	unchanged, err := f.store.Conversation(ctx, other.ID)
	if err != nil {
		t.Fatal(err)
	}
	if unchanged.PreviewSender != "Sam" {
		t.Errorf("other conversation's preview sender = %q, want it left alone", unchanged.PreviewSender)
	}
}

// TestSenderName_CorrectsAnAlreadyStoredReplyQuoteToo confirms a
// connector resolving a sender's real name after the fact also fixes a
// reply already quoting one of their messages under the weaker name it
// carried when the reply was first stored (see store.resolveReply): a
// reply keeps its own copy of the quoted sender's name, so correcting
// the sender's own messages is not enough on its own.
func TestSenderName_CorrectsAnAlreadyStoredReplyQuoteToo(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	chat := f.conversation(t, "chat", "Chat", domain.KindDirect)

	f.ingest.Incoming(ctx, "wa", chat.RemoteID, domain.Message{
		RemoteID: "100", SenderID: "alex", SenderName: "WhatsApp user", Text: "I'm about to try", Created: 1,
	})
	f.ingest.Incoming(ctx, "wa", chat.RemoteID, domain.Message{
		RemoteID: "101", SenderID: "alex", SenderName: "WhatsApp user", Text: "sure", Created: 2,
		ReplyTo: &domain.Reply{RemoteID: "100", SenderName: "WhatsApp user", Text: "I'm about to try"},
	})

	f.ingest.SenderName(ctx, "wa", "alex", "Alex Chen")

	page, _, _, err := f.commands.Messages(ctx, chat.ID, "", 0)
	if err != nil || len(page) != 2 {
		t.Fatalf("Messages = %+v, %v", page, err)
	}

	reply := page[1]
	if reply.ReplyTo == nil || reply.ReplyTo.SenderName != "Alex Chen" {
		t.Errorf("reply.ReplyTo = %+v, want its quoted sender corrected to Alex Chen", reply.ReplyTo)
	}
}

// TestIncoming_DoesNotNotifyForAMessageMissedWhileOffline confirms a
// message sent long before it arrives, as both services deliver what was
// missed while the helper was offline, still counts as unread but raises
// no notification: starting up must not replay a burst of old ones.
func TestIncoming_DoesNotNotifyForAMessageMissedWhileOffline(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	chat := f.conversation(t, "chat", "Alex", domain.KindDirect)
	m := incoming("in-1", "From this morning")
	m.Created = time.Now().Add(-time.Hour).UnixMilli()

	f.ingest.Incoming(ctx, "wa", chat.RemoteID, m)

	if got := f.notifier.all(); len(got) != 0 {
		t.Errorf("notifications = %v, want none for a missed message", got)
	}

	if got, err := f.store.Conversation(ctx, chat.ID); err != nil || got.Unread != 1 {
		t.Errorf("unread = %d, %v; want 1", got.Unread, err)
	}
}

func TestIncoming_NotifiesWithTheConversationID(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	chat := f.conversation(t, "chat", "Alex", domain.KindDirect)

	f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming("in-1", "First"))

	if got := f.notifier.conversations(); !slices.Equal(got, []string{chat.ID}) {
		t.Errorf("notified conversations = %v, want [%s]", got, chat.ID)
	}
}

func TestIncoming_FollowsSettingsMuteAndFocus(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	chat := f.conversation(t, "chat", "Alex", domain.KindDirect)
	group := f.conversation(t, "group", "Climbing Crew", domain.KindGroup)

	f.commands.ApplySettings(app.Settings{Notifications: true, NotificationDetail: "nameOnly"})
	f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming("hidden", "secret"))
	f.ingest.Incoming(ctx, "wa", group.RemoteID, domain.Message{RemoteID: "g", SenderName: "Priya", Text: "hi", Created: time.Now().UnixMilli()})

	if _, err := f.commands.SetMuted(ctx, chat.ID, true); err != nil {
		t.Fatal(err)
	}
	f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming("muted", "quiet"))

	if _, err := f.commands.SetMuted(ctx, chat.ID, false); err != nil {
		t.Fatal(err)
	}
	if err := f.commands.SetFocus(ctx, chat.ID, true); err != nil {
		t.Fatal(err)
	}
	f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming("seen", "looking"))

	want := []string{"Alex: New message", "Priya · Climbing Crew: New message"}
	if got := f.notifier.all(); !slices.Equal(got, want) {
		t.Errorf("notifications = %v, want %v", got, want)
	}

	if seen, _ := f.store.Conversation(ctx, chat.ID); seen.Unread != 0 {
		t.Errorf("focused chat unread = %d, want 0", seen.Unread)
	}
}

// TestIncoming_NotificationDetailControlsHowMuchANotificationShows checks
// the three detail levels directly, and that a Settings value carrying
// only the older NotificationPreview boolean (no NotificationDetail at
// all) still resolves to the matching level, so a UI built before the
// three-level setting existed keeps working.
func TestIncoming_NotificationDetailControlsHowMuchANotificationShows(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		settings app.Settings
		want     string
	}{
		{"name and message", app.Settings{Notifications: true, NotificationDetail: "nameAndMessage"}, "Alex: secret"},
		{"name only", app.Settings{Notifications: true, NotificationDetail: "nameOnly"}, "Alex: New message"},
		{"nothing", app.Settings{Notifications: true, NotificationDetail: "none"}, "OmaMessenger: New message"},
		{"migrated from preview true", app.Settings{Notifications: true, NotificationPreview: true}, "Alex: secret"},
		{"migrated from preview false", app.Settings{Notifications: true, NotificationPreview: false}, "Alex: New message"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			f := newFixture(t, false)
			ctx := t.Context()
			chat := f.conversation(t, "chat", "Alex", domain.KindDirect)

			f.commands.ApplySettings(c.settings)
			f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming("in-1", "secret"))

			if got := f.notifier.all(); !slices.Equal(got, []string{c.want}) {
				t.Errorf("notifications = %v, want [%s]", got, c.want)
			}
		})
	}
}

func TestIncoming_IgnoresUnknownConversations(t *testing.T) {
	t.Parallel()

	f := newFixture(t, false)
	f.ingest.Incoming(t.Context(), "wa", "nowhere", incoming("x", "lost"))

	if len(f.published.take()) != 0 || len(f.notifier.all()) != 0 {
		t.Error("message for an unknown conversation published or notified")
	}
}

func TestHistory_NeverNotifiesOrReadsOnArrival(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	chat := f.conversation(t, "chat", "Alex", domain.KindDirect)
	if err := f.commands.SetFocus(ctx, chat.ID, true); err != nil {
		t.Fatal(err)
	}

	m := incoming("h-1", "earlier")
	m.Status = domain.StatusReceived
	f.ingest.History(ctx, "wa", chat.RemoteID, m)
	f.ingest.History(ctx, "wa", "nowhere", m)

	// History never counts towards unread, even for a message that looks
	// unread on its own fields: the service's own count, synced
	// separately through Unread, is authoritative.
	if got, _ := f.store.Conversation(ctx, chat.ID); got.Unread != 0 {
		t.Errorf("unread = %d, want 0", got.Unread)
	}

	if len(f.notifier.all()) != 0 {
		t.Error("history notified")
	}

	want := []string{app.EventMessageAdded, app.EventConversationUpdated}
	if got := f.published.take(); !slices.Equal(got, want) {
		t.Errorf("events = %v, want %v", got, want)
	}
}

func TestEdited_UpdatesTheStoredMessageAndPublishes(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	chat := f.conversation(t, "chat", "Alex", domain.KindDirect)
	f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming("e1", "first"))
	f.published.take()

	f.ingest.Edited(ctx, "wa", chat.RemoteID, domain.Message{RemoteID: "e1", SenderID: "alex", Text: "fixed"})

	if got := f.published.take(); !slices.Equal(got, []string{app.EventMessageUpdated}) {
		t.Errorf("events = %v, want %v", got, []string{app.EventMessageUpdated})
	}

	messages, _, err := f.store.Messages(ctx, chat.ID, "", 10)
	if err != nil || len(messages) != 1 || messages[0].Text != "fixed" || !messages[0].Edited {
		t.Fatalf("messages = %+v, %v; want the text updated and edited set", messages, err)
	}
}

func TestEdited_UpdatesFormatting(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	chat := f.conversation(t, "chat", "Alex", domain.KindDirect)
	f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming("e1", "first"))
	f.published.take()

	spans := []domain.Span{{Kind: domain.SpanBold, Start: 0, End: 5}}
	f.ingest.Edited(ctx, "wa", chat.RemoteID, domain.Message{RemoteID: "e1", SenderID: "alex", Text: "fixed", Formatting: spans})

	messages, _, err := f.store.Messages(ctx, chat.ID, "", 10)
	if err != nil || len(messages) != 1 || !slices.Equal(messages[0].Formatting, spans) {
		t.Fatalf("messages = %+v, %v; want formatting %+v", messages, err, spans)
	}
}

func TestEdited_IgnoresUnknownConversationsAndMessages(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	chat := f.conversation(t, "chat", "Alex", domain.KindDirect)

	f.ingest.Edited(ctx, "wa", "nowhere", domain.Message{RemoteID: "e1", Text: "x"})
	f.ingest.Edited(ctx, "wa", chat.RemoteID, domain.Message{RemoteID: "missing", Text: "x"})

	if len(f.published.take()) != 0 {
		t.Error("an unknown edit published an event")
	}
}

// TestReacted_UpdatesTheStoredMessageAndPublishes confirms the store
// update is immediate, while the event it publishes is coalesced: it
// only appears once coalesceWindow has passed (see
// scheduleMessageUpdate).
func TestReacted_UpdatesTheStoredMessageAndPublishes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, ctx := freshFixture(t)
		chat := f.conversation(t, "chat", "Alex", domain.KindDirect)
		f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming("e1", "hi"))
		f.published.take()

		reactions := []domain.Reaction{{Emoji: "👍", Count: 1, Mine: true}}
		f.ingest.Reacted(ctx, "wa", chat.RemoteID, "e1", reactions)

		messages, _, err := f.store.Messages(ctx, chat.ID, "", 10)
		if err != nil || len(messages) != 1 || !slices.Equal(messages[0].Reactions, reactions) || messages[0].Text != "hi" {
			t.Fatalf("messages = %+v, %v; want the reactions set and the text untouched", messages, err)
		}

		time.Sleep(time.Second)
		synctest.Wait()

		if got := f.published.take(); !slices.Equal(got, []string{app.EventMessageUpdated}) {
			t.Errorf("events = %v, want %v", got, []string{app.EventMessageUpdated})
		}
	})
}

// TestReacted_SkipsPublishingWhenTheTallyIsUnchanged reproduces a
// service resending its own reaction state without anything actually
// moving: a toggle that leaves the stored tally exactly as it was
// must never publish a fresh message.updated event for it.
func TestReacted_SkipsPublishingWhenTheTallyIsUnchanged(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, ctx := freshFixture(t)
		chat := f.conversation(t, "chat", "Alex", domain.KindDirect)
		f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming("e1", "hi"))

		reactions := []domain.Reaction{{Emoji: "👍", Count: 1, Mine: true}}
		f.ingest.Reacted(ctx, "wa", chat.RemoteID, "e1", reactions)
		time.Sleep(time.Second)
		synctest.Wait()
		f.published.take()

		f.ingest.Reacted(ctx, "wa", chat.RemoteID, "e1", reactions)
		time.Sleep(time.Second)
		synctest.Wait()

		if got := f.published.take(); len(got) != 0 {
			t.Errorf("events = %v, want none for an unchanged reaction tally", got)
		}
	})
}

// TestReacted_CoalescesABurstIntoOneEventWithTheLatestState
// reproduces the security finding directly: a reaction toggled many
// times in quick succession must produce at most one message.updated
// event, carrying the latest tally, rather than one per toggle.
func TestReacted_CoalescesABurstIntoOneEventWithTheLatestState(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, ctx := freshFixture(t)
		chat := f.conversation(t, "chat", "Alex", domain.KindDirect)
		f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming("e1", "hi"))
		f.published.take()

		for i := 1; i <= 5; i++ {
			f.ingest.Reacted(ctx, "wa", chat.RemoteID, "e1", []domain.Reaction{{Emoji: "👍", Count: i, Mine: true}})
			time.Sleep(50 * time.Millisecond) // well inside coalesceWindow
		}

		time.Sleep(time.Second)
		synctest.Wait()

		got, ok := f.published.lastOf(app.EventMessageUpdated).(domain.Message)
		if !ok {
			t.Fatal("no message.updated event was published for the burst")
		}
		if len(got.Reactions) != 1 || got.Reactions[0].Count != 5 {
			t.Errorf("published reactions = %+v, want the burst's latest count 5", got.Reactions)
		}

		if events := f.published.take(); !slices.Equal(events, []string{app.EventMessageUpdated}) {
			t.Errorf("events = %v, want exactly one %v for the whole burst", events, app.EventMessageUpdated)
		}
	})
}

func TestReacted_IgnoresUnknownConversationsAndMessages(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	chat := f.conversation(t, "chat", "Alex", domain.KindDirect)

	f.ingest.Reacted(ctx, "wa", "nowhere", "e1", []domain.Reaction{{Emoji: "👍", Count: 1}})
	f.ingest.Reacted(ctx, "wa", chat.RemoteID, "missing", []domain.Reaction{{Emoji: "👍", Count: 1}})

	if len(f.published.take()) != 0 {
		t.Error("an unknown reaction change published an event")
	}
}

func TestDeleted_RemovesMessagesAndPublishes(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	chat := f.conversation(t, "chat", "Alex", domain.KindDirect)
	f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming("d1", "first"))
	f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming("d2", "second"))
	f.published.take()

	f.ingest.Deleted(ctx, "wa", []string{chat.RemoteID}, []string{"d2"})

	want := []string{app.EventMessageRemoved, app.EventConversationUpdated, app.EventUnreadChanged}
	if got := f.published.take(); !slices.Equal(got, want) {
		t.Errorf("events = %v, want %v", got, want)
	}

	messages, _, err := f.store.Messages(ctx, chat.ID, "", 10)
	if err != nil || len(messages) != 1 || messages[0].Text != "first" {
		t.Fatalf("messages after delete = %+v, %v", messages, err)
	}

	if got, _ := f.store.Conversation(ctx, chat.ID); got.Preview != "first" || got.Unread != 1 {
		t.Errorf("conversation after delete = %+v", got)
	}
}

// TestDeleted_CancelsAPendingCoalescedUpdateForTheSameMessage
// reproduces the ordering the security finding called out: a reaction
// still waiting out its coalesce window when the same message is
// deleted must never publish its own update afterwards and resurrect
// a message the UI was just told is gone.
func TestDeleted_CancelsAPendingCoalescedUpdateForTheSameMessage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, ctx := freshFixture(t)
		chat := f.conversation(t, "chat", "Alex", domain.KindDirect)
		f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming("d1", "first"))
		f.published.take()

		f.ingest.Reacted(ctx, "wa", chat.RemoteID, "d1", []domain.Reaction{{Emoji: "👍", Count: 1}})
		f.ingest.Deleted(ctx, "wa", []string{chat.RemoteID}, []string{"d1"})

		time.Sleep(time.Second)
		synctest.Wait()

		if got := f.published.take(); slices.Contains(got, app.EventMessageUpdated) {
			t.Errorf("events = %v, want no %s after the message was already removed", got, app.EventMessageUpdated)
		}
	})
}

func TestDeleted_IgnoresAnEmptyOrUnknownBatch(t *testing.T) {
	t.Parallel()

	f := newFixture(t, false)
	f.ingest.Deleted(t.Context(), "wa", []string{"nowhere"}, []string{"x"})
	f.ingest.Deleted(t.Context(), "wa", nil, nil)

	if len(f.published.take()) != 0 {
		t.Error("deleting nothing published an event")
	}
}

func TestUnread_TakesTheServicesCount(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	chat := f.conversation(t, "chat", "Alex", domain.KindDirect)
	f.ingest.Unread(ctx, "wa", chat.RemoteID, 2)
	f.published.take()

	f.ingest.Unread(ctx, "wa", chat.RemoteID, 0)
	f.ingest.Unread(ctx, "wa", chat.RemoteID, 0)
	f.ingest.Unread(ctx, "wa", "nowhere", 4)

	if got, _ := f.store.Conversation(ctx, chat.ID); got.Unread != 0 {
		t.Errorf("unread = %d, want 0", got.Unread)
	}

	want := []string{app.EventConversationUpdated, app.EventUnreadChanged}
	if got := f.published.take(); !slices.Equal(got, want) {
		t.Errorf("events = %v, want %v once", got, want)
	}
}

func TestAccountStatus_RecordsAndPublishes(t *testing.T) {
	t.Parallel()

	f := newFixture(t, false)
	f.ingest.AccountStatus(t.Context(), "wa", domain.AccountConnected, "Ready")
	f.ingest.AccountStatus(t.Context(), "missing", domain.AccountError, "ignored")

	if a := f.published.last(); a.(app.AccountView).Status != domain.AccountConnected {
		t.Errorf("published %+v", a)
	}

	if got := f.published.take(); !slices.Equal(got, []string{app.EventAccountUpdated}) {
		t.Errorf("events = %v", got)
	}
}

// TestAccountStatus_PublishesAttachmentLimit confirms a reconnect's own
// account.updated event still carries the account's attachment limit,
// the same shape accounts.list reports: WhatsApp's own reconnect cycle
// fires this far more often than Telegram's, and a bare domain.Account
// here (no such field at all) silently wiped the composer's attach
// hint the next time one arrived - the report this covers found no
// "Up to …" tooltip for WhatsApp, but a working one for Telegram.
func TestAccountStatus_PublishesAttachmentLimit(t *testing.T) {
	t.Parallel()

	f := newFixture(t, false)
	f.limiter.limits["wa "+domain.MediaFile] = 123456

	f.ingest.AccountStatus(t.Context(), "wa", domain.AccountConnected, "Ready")

	view, ok := f.published.last().(app.AccountView)
	if !ok {
		t.Fatalf("published %T, want app.AccountView", f.published.last())
	}
	if view.AttachmentLimit != 123456 {
		t.Errorf("AttachmentLimit = %d, want 123456", view.AttachmentLimit)
	}
}

func TestContactAndConversation_AreRecorded(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)

	f.ingest.Contact(ctx, domain.Contact{AccountID: "wa", RemoteID: "c1", Name: "Ben"})
	f.ingest.Conversation(ctx, domain.Conversation{AccountID: "wa", RemoteID: "r1", Title: "Ben", Kind: domain.KindGroup, Members: 4})
	f.ingest.Conversation(ctx, domain.Conversation{AccountID: "wa"}) // invalid: ignored

	if c, err := f.store.Contact(ctx, "wa", "c1"); err != nil || c.Name != "Ben" {
		t.Errorf("contact = %+v, %v", c, err)
	}

	conv, err := f.store.ConversationByRemote(ctx, "wa", "r1")
	if err != nil || conv.Members != 4 {
		t.Errorf("conversation = %+v, %v", conv, err)
	}

	if got := f.published.take(); !slices.Equal(got, []string{app.EventConversationUpdated}) {
		t.Errorf("events = %v", got)
	}
}

func TestOutgoingStatus_PublishesForwardProgressOnly(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	f.conversation(t, "chat", "Chat", domain.KindDirect)
	m, _ := f.commands.Send(ctx, "chat", "hi", app.SendOptions{AttachmentPath: "", ReplyToID: "", Mentions: nil})
	f.published.take()

	f.ingest.OutgoingStatus(ctx, m.ID, "remote-1", domain.StatusRead)
	f.ingest.OutgoingStatus(ctx, m.ID, "", domain.StatusDelivered) // late receipt
	f.ingest.OutgoingStatus(ctx, "missing", "", domain.StatusSent)

	if got := f.published.take(); !slices.Equal(got, []string{app.EventMessageUpdated}) {
		t.Errorf("events = %v", got)
	}
}

// TestIncoming_NotifiesWithNoNameOrTextByDefault confirms a notification
// names no sender and shows no text until the user asks for more:
// Omarchy's own notification service keeps a copy of every notification
// where other local programs can read it.
func TestIncoming_NotifiesWithNoNameOrTextByDefault(t *testing.T) {
	t.Parallel()

	f := newFixture(t, false)
	chat := f.conversation(t, "chat", "Alex", domain.KindDirect)

	f.ingest.Incoming(t.Context(), "wa", chat.RemoteID, incoming("in-1", "First"))

	if got := f.notifier.all(); !slices.Equal(got, []string{"OmaMessenger: New message"}) {
		t.Errorf("notifications = %v, want only the generic notice", got)
	}
}
