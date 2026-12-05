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
// leaves one whose preview already names someone else untouched. The
// publish is coalesced per conversation id (see
// scheduleConversationUpdate), so the test runs inside synctest and
// waits out coalesceWindow before checking what was published.
func TestSenderName_RefreshesTheConversationThatChangedItPublishesOnlyThat(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, ctx := freshFixture(t)
		group := f.conversation(t, "group", "Weekend plans", domain.KindGroup)
		other := f.conversation(t, "other", "Different chat", domain.KindDirect)

		f.ingest.Incoming(ctx, "wa", group.RemoteID, incoming("in-1", "Thanks"))
		f.ingest.Incoming(ctx, "wa", other.RemoteID, domain.Message{RemoteID: "in-2", SenderID: "sam", SenderName: "Sam", Text: "hi", Created: 1})
		f.published.take()

		f.ingest.SenderName(ctx, "wa", "alex", "Alex Chen")

		time.Sleep(time.Second) // past coalesceWindow
		synctest.Wait()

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
	})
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

// TestEdited_UpdatesTheStoredMessageAndPublishes confirms the store
// update is immediate, while the event it publishes is coalesced: it
// only appears once coalesceWindow has passed (see
// scheduleMessageUpdate), the same as a reaction update.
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

// TestUnread_TakesTheServicesCount confirms Unread records the
// service's count and publishes it once it settles. A service can
// repeat this report on every poll, so the publish is coalesced per
// conversation id (see scheduleConversationUpdate), and the test runs
// inside synctest and waits out coalesceWindow before checking what
// was published.
func TestUnread_TakesTheServicesCount(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, ctx := freshFixture(t)
		chat := f.conversation(t, "chat", "Alex", domain.KindDirect)
		f.ingest.Unread(ctx, "wa", chat.RemoteID, 2)
		time.Sleep(time.Second) // past coalesceWindow
		synctest.Wait()
		f.published.take()

		f.ingest.Unread(ctx, "wa", chat.RemoteID, 0)
		f.ingest.Unread(ctx, "wa", chat.RemoteID, 0)
		f.ingest.Unread(ctx, "wa", "nowhere", 4)

		time.Sleep(time.Second)
		synctest.Wait()

		if got, _ := f.store.Conversation(ctx, chat.ID); got.Unread != 0 {
			t.Errorf("unread = %d, want 0", got.Unread)
		}

		want := []string{app.EventConversationUpdated, app.EventUnreadChanged}
		if got := f.published.take(); !slices.Equal(got, want) {
			t.Errorf("events = %v, want %v once", got, want)
		}
	})
}

// TestUnread_CoalescesAFloodOfAlternatingCounts reproduces a service
// reporting an unread count that flips back and forth faster than the
// UI needs to see it, and confirms the coalescer caps the publish
// rate: 1000 alternating reports produce only a handful of
// conversation.updated events, settling on the final count.
func TestUnread_CoalescesAFloodOfAlternatingCounts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, ctx := freshFixture(t)
		chat := f.conversation(t, "chat", "Alex", domain.KindDirect)

		for i := range 1000 {
			count := 0
			if i%2 == 0 {
				count = 3
			}
			f.ingest.Unread(ctx, "wa", chat.RemoteID, count)
		}

		time.Sleep(time.Second) // past coalesceWindow
		synctest.Wait()

		got := f.published.take()
		if len(got) > 5 {
			t.Errorf("events = %d, want at most a handful for 1000 alternating reports", len(got))
		}

		if got, _ := f.store.Conversation(ctx, chat.ID); got.Unread != 0 {
			t.Errorf("unread = %d, want the final value 0", got.Unread)
		}
	})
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

// TestContactAndConversation_AreRecorded confirms a brand new
// conversation is published once a fresh conversation is created, through
// the same coalescer a later, real change uses (see
// TestConversation_RepublishesOnlyARealChangeCoalesced), so the test
// waits out coalesceWindow the same way.
func TestContactAndConversation_AreRecorded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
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

		time.Sleep(time.Second) // past coalesceWindow
		synctest.Wait()

		if got := f.published.take(); !slices.Equal(got, []string{app.EventConversationUpdated}) {
			t.Errorf("events = %v", got)
		}
	})
}

// TestConversation_SkipsAFloodOfUnchangedReports reproduces a connector
// reporting the same, already-stored conversation on every one of a
// flood of incoming messages (see the whatsapp and telegram connectors'
// own ensureChat/resolveConversation): none of them changes the
// conversation's title, kind or member count, so none may write to the
// store or publish a conversation.updated event, however many there are.
func TestConversation_SkipsAFloodOfUnchangedReports(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, ctx := freshFixture(t)
		chat := f.conversation(t, "chat", "Alex", domain.KindDirect)

		for range 1000 {
			f.ingest.Conversation(ctx, domain.Conversation{
				AccountID: "wa", RemoteID: chat.RemoteID, Kind: domain.KindDirect, Title: "Alex",
			})
		}

		time.Sleep(time.Second) // past coalesceWindow, in case anything slipped through
		synctest.Wait()

		if got := f.published.take(); len(got) != 0 {
			t.Errorf("events = %v, want none for 1000 unchanged conversation reports", got)
		}
	})
}

// TestConversation_RepublishesOnlyARealChangeCoalesced confirms a real
// title change - a group renamed - still publishes, through the same
// per-conversation coalescer SenderName's own fan-out uses (see
// scheduleConversationUpdate), so a title that keeps flapping cannot
// flood the UI either: a burst of reports ending on one final title
// publishes that title exactly once.
func TestConversation_RepublishesOnlyARealChangeCoalesced(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, ctx := freshFixture(t)
		chat := f.conversation(t, "chat", "Weekend plans", domain.KindGroup)

		for _, title := range []string{"Weekend plans!", "Weekend plans!!", "Weekend trip"} {
			f.ingest.Conversation(ctx, domain.Conversation{
				AccountID: "wa", RemoteID: chat.RemoteID, Kind: domain.KindGroup, Title: title,
			})
		}

		time.Sleep(time.Second) // past coalesceWindow
		synctest.Wait()

		if got := f.published.take(); !slices.Equal(got, []string{app.EventConversationUpdated}) {
			t.Errorf("events = %v, want exactly one conversation update", got)
		}

		updated, err := f.store.Conversation(ctx, chat.ID)
		if err != nil || updated.Title != "Weekend trip" {
			t.Errorf("conversation after a flapping title = %+v, %v; want its final title", updated, err)
		}
	})
}

// TestOutgoingStatus_PublishesForwardProgressOnly confirms the store
// update is immediate, while the event it publishes is coalesced (see
// scheduleMessageUpdate), the same as a reaction or edit update: a
// service repeating or racing a receipt cannot flood the UI.
func TestOutgoingStatus_PublishesForwardProgressOnly(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, ctx := freshFixture(t)
		f.conversation(t, "chat", "Chat", domain.KindDirect)
		m, _ := f.commands.Send(ctx, "chat", "hi", app.SendOptions{AttachmentPath: "", ReplyToID: "", Mentions: nil})
		f.published.take()

		f.ingest.OutgoingStatus(ctx, m.ID, "remote-1", domain.StatusRead)
		f.ingest.OutgoingStatus(ctx, m.ID, "", domain.StatusDelivered) // late receipt
		f.ingest.OutgoingStatus(ctx, "missing", "", domain.StatusSent)

		time.Sleep(time.Second)
		synctest.Wait()

		if got := f.published.take(); !slices.Equal(got, []string{app.EventMessageUpdated}) {
			t.Errorf("events = %v", got)
		}
	})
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
