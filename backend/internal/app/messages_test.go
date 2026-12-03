package app_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/timlittle/omamessenger/backend/internal/app"
	"github.com/timlittle/omamessenger/backend/internal/connector"
	"github.com/timlittle/omamessenger/backend/internal/domain"
)

func TestMessages_ValidatesInput(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	f.conversation(t, "chat", "Chat", domain.KindDirect)

	page, more, unavailable, err := f.commands.Messages(ctx, "chat", "", 0)
	if err != nil || len(page) != 0 || more || unavailable {
		t.Fatalf("Messages(empty chat) = %v, %t, %t, %v", page, more, unavailable, err)
	}

	tests := []struct {
		name           string
		conversationID string
		limit          int
		want           error
	}{
		{"no conversation", " ", 10, app.ErrInvalidInput},
		{"negative limit", "chat", -1, app.ErrInvalidInput},
		{"limit too large", "chat", app.MaxPageSize + 1, app.ErrInvalidInput},
		{"unknown conversation", "missing", 10, domain.ErrNotFound},
	}

	for _, tt := range tests {
		if _, _, _, err := f.commands.Messages(ctx, tt.conversationID, "", tt.limit); !errors.Is(err, tt.want) {
			t.Errorf("%s: Messages = %v, want %v", tt.name, err, tt.want)
		}
	}
}

func TestSend_StoresPublishesAndDispatches(t *testing.T) {
	t.Parallel()

	f := newFixture(t, false)
	f.conversation(t, "chat", "Chat", domain.KindDirect)

	m, err := f.commands.Send(t.Context(), "chat", "  send this  ", app.SendOptions{AttachmentPath: "", ReplyToID: "", Mentions: nil})
	if err != nil || m.Text != "send this" || !m.Outgoing || m.Status != domain.StatusPending {
		t.Fatalf("Send = %+v, %v", m, err)
	}

	if !slices.Equal(f.dispatcher.sent, []string{"send this"}) {
		t.Errorf("dispatched = %v", f.dispatcher.sent)
	}

	want := []string{app.EventMessageAdded, app.EventConversationUpdated}
	if got := f.published.take(); !slices.Equal(got, want) {
		t.Errorf("events = %v, want %v", got, want)
	}
}

// TestSend_ArmsExpiryFromTheChatsDisappearingTimer confirms a message
// sent into a chat with a disappearing timer carries that same period,
// counted from now like every outgoing message, so it vanishes locally
// on the same schedule the service applies on its own end, and that a
// chat with no timer sends an ordinary message.
func TestSend_ArmsExpiryFromTheChatsDisappearingTimer(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	chat := f.conversation(t, "chat", "Chat", domain.KindDirect)
	if _, err := f.store.SetDisappearingTimer(ctx, chat.ID, 86400); err != nil {
		t.Fatal(err)
	}

	m, err := f.commands.Send(ctx, "chat", "send this", app.SendOptions{})
	if err != nil || m.ExpiresAt == 0 {
		t.Fatalf("Send into a disappearing chat = %+v, %v; want an armed expiry", m, err)
	}

	if sent := f.dispatcher.last(); sent.ExpireAfter != 86400 {
		t.Errorf("dispatched message.ExpireAfter = %d, want 86400", sent.ExpireAfter)
	}

	plain := f.conversation(t, "plain", "Plain", domain.KindDirect)
	m, err = f.commands.Send(ctx, plain.ID, "hi", app.SendOptions{})
	if err != nil || m.ExpiresAt != 0 {
		t.Fatalf("Send into an ordinary chat = %+v, %v; want no expiry", m, err)
	}
}

func TestSend_StoresMentions(t *testing.T) {
	t.Parallel()

	f := newFixture(t, false)
	f.conversation(t, "chat", "Chat", domain.KindGroup)

	mentions := []domain.Mention{{UserID: "u1", Name: "Nadia", Offset: 3, Length: 6}}
	m, err := f.commands.Send(t.Context(), "chat", "hi @Nadia", app.SendOptions{AttachmentPath: "", ReplyToID: "", Mentions: mentions})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(m.Mentions, mentions) {
		t.Errorf("Mentions = %+v, want %+v", m.Mentions, mentions)
	}

	reloaded, _, _, err := f.commands.Messages(t.Context(), "chat", "", 0)
	if err != nil || len(reloaded) != 1 || !slices.Equal(reloaded[0].Mentions, mentions) {
		t.Errorf("reloaded mentions = %+v, %v, want %+v", reloaded, err, mentions)
	}
}

// TestSend_ReturnsTheConfirmedMessageWhenTheDispatcherIsFast reproduces a
// bubble stuck showing the pending clock glyph forever: a connector such
// as Telegram's can confirm delivery, through the sink, before its Send
// call returns. That confirmation's message.updated notification reaches
// the UI first; if the messages.send reply that follows still carried
// the pending message handed to the dispatcher, applying it after would
// regress the bubble back to pending with no later update to fix it.
func TestSend_ReturnsTheConfirmedMessageWhenTheDispatcherIsFast(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	f.conversation(t, "chat", "Chat", domain.KindDirect)
	f.dispatcher.onRun = func(m domain.Message) {
		f.ingest.OutgoingStatus(ctx, m.ID, "remote-1", domain.StatusSent)
	}

	m, err := f.commands.Send(ctx, "chat", "send this", app.SendOptions{AttachmentPath: "", ReplyToID: "", Mentions: nil})
	if err != nil || m.Status != domain.StatusSent || m.RemoteID != "remote-1" {
		t.Fatalf("Send = %+v, %v; want the confirmed, sent copy", m, err)
	}
}

func TestSend_UpdatesActivityButKeepsAHiddenChatHidden(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	chat := f.conversation(t, "chat", "Chat", domain.KindDirect)

	if _, err := f.commands.SetHidden(ctx, chat.ID, true); err != nil {
		t.Fatal(err)
	}

	before, err := f.store.Conversation(ctx, chat.ID)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := f.commands.Send(ctx, chat.ID, "hi", app.SendOptions{AttachmentPath: "", ReplyToID: "", Mentions: nil}); err != nil {
		t.Fatal(err)
	}

	after, err := f.store.Conversation(ctx, chat.ID)
	if err != nil {
		t.Fatal(err)
	}

	if !after.Hidden {
		t.Errorf("Conversation after Send = %+v, want Hidden to stand", after)
	}
	if after.LastActivity <= before.LastActivity {
		t.Errorf("LastActivity after Send = %d, want it to advance past %d", after.LastActivity, before.LastActivity)
	}
}

func TestSend_WithReplyToFillsTheQuoteAndPassesItToTheConnector(t *testing.T) {
	t.Parallel()

	f := newFixture(t, false)
	f.conversation(t, "chat", "Chat", domain.KindDirect)

	quoted, err := f.commands.Send(t.Context(), "chat", "original", app.SendOptions{AttachmentPath: "", ReplyToID: "", Mentions: nil})
	if err != nil {
		t.Fatal(err)
	}

	reply, err := f.commands.Send(t.Context(), "chat", "sure", app.SendOptions{AttachmentPath: "", ReplyToID: quoted.ID, Mentions: nil})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	if reply.ReplyTo == nil || reply.ReplyTo.SenderName != "You" || reply.ReplyTo.Text != "original" {
		t.Fatalf("reply.ReplyTo = %+v, want it to quote the first message", reply.ReplyTo)
	}

	if sent := f.dispatcher.last(); sent.ReplyTo == nil || sent.ReplyTo.Text != "original" {
		t.Errorf("dispatched message's ReplyTo = %+v, want the quote", sent.ReplyTo)
	}
}

// TestSend_WithReplyToAContactsMessageCarriesThatSendersID confirms a
// reply built from resolveReplyTo carries the quoted message's own
// sender id, not just its name: RefreshSenderName needs it to scope a
// later name correction to the sender who actually sent the quoted
// message (see store/sendernames.go).
func TestSend_WithReplyToAContactsMessageCarriesThatSendersID(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	chat := f.conversation(t, "chat", "Chat", domain.KindDirect)
	f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming("in-1", "original"))

	page, _, _, err := f.commands.Messages(ctx, chat.ID, "", 0)
	if err != nil || len(page) != 1 {
		t.Fatalf("Messages = %+v, %v", page, err)
	}
	quoted := page[0]

	reply, err := f.commands.Send(ctx, "chat", "sure", app.SendOptions{AttachmentPath: "", ReplyToID: quoted.ID, Mentions: nil})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	if reply.ReplyTo == nil || reply.ReplyTo.SenderID != "alex" {
		t.Errorf("reply.ReplyTo = %+v, want SenderID alex, the quoted message's own sender", reply.ReplyTo)
	}
}

// TestSend_WithReplyToOwnMessageMarksSenderAsSelf confirms a reply to
// one of this account's own messages carries "self" as the quote's
// sender, not the "" an outgoing message is stored with: a connector's
// own cached key for the quoted message can have been poisoned by a
// group member reusing its id (see docs/decisions.md), and "" would
// tell the connector to fall back to that cache instead of crediting
// the quote correctly.
func TestSend_WithReplyToOwnMessageMarksSenderAsSelf(t *testing.T) {
	t.Parallel()

	f := newFixture(t, false)
	f.conversation(t, "chat", "Chat", domain.KindDirect)

	quoted, err := f.commands.Send(t.Context(), "chat", "original", app.SendOptions{AttachmentPath: "", ReplyToID: "", Mentions: nil})
	if err != nil {
		t.Fatal(err)
	}

	reply, err := f.commands.Send(t.Context(), "chat", "sure", app.SendOptions{AttachmentPath: "", ReplyToID: quoted.ID, Mentions: nil})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	if reply.ReplyTo == nil || reply.ReplyTo.SenderID != "self" {
		t.Errorf("reply.ReplyTo = %+v, want SenderID self for a quote of this account's own message", reply.ReplyTo)
	}
}

func TestSend_RefusedMessageIsFailedNotAnError(t *testing.T) {
	t.Parallel()

	f := newFixture(t, false)
	f.conversation(t, "chat", "Chat", domain.KindDirect)
	f.dispatcher.err = errors.New("offline")

	m, err := f.commands.Send(t.Context(), "chat", "hello", app.SendOptions{AttachmentPath: "", ReplyToID: "", Mentions: nil})
	if err != nil || m.Status != domain.StatusFailed {
		t.Fatalf("Send = %+v, %v; want a failed message", m, err)
	}

	stored, err := f.store.Message(t.Context(), m.ID)
	if err != nil || stored.Status != domain.StatusFailed {
		t.Errorf("stored = %+v, %v", stored, err)
	}

	want := []string{app.EventMessageAdded, app.EventConversationUpdated, app.EventMessageUpdated}
	if got := f.published.take(); !slices.Equal(got, want) {
		t.Errorf("events = %v, want %v", got, want)
	}
}

// TestSend_RejectsInvalidInput confirms Send refuses blank or oversize
// text, an unknown conversation, and a reply to a message that is
// unknown or belongs to a different conversation.
func TestSend_RejectsInvalidInput(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	f.conversation(t, "chat", "Chat", domain.KindDirect)
	f.conversation(t, "other", "Other", domain.KindDirect)

	elsewhere, err := f.commands.Send(ctx, "other", "hi", app.SendOptions{})
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name, conversationID, text, replyToID string
		want                                  error
	}{
		{"blank text", "chat", "  ", "", app.ErrInvalidInput},
		{"text too long", "chat", strings.Repeat("a", domain.MaxTextLength+1), "", app.ErrInvalidInput},
		{"unknown conversation", "missing", "text", "", domain.ErrNotFound},
		{"reply from another conversation", "chat", "sure", elsewhere.ID, app.ErrInvalidInput},
		{"unknown reply target", "chat", "sure", "missing", domain.ErrNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			opts := app.SendOptions{ReplyToID: tt.replyToID}
			if _, err := f.commands.Send(ctx, tt.conversationID, tt.text, opts); !errors.Is(err, tt.want) {
				t.Errorf("Send = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestRetry_SendsAFailedMessageAgain(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	f.conversation(t, "chat", "Chat", domain.KindDirect)
	f.dispatcher.err = errors.New("offline")

	failed, _ := f.commands.Send(ctx, "chat", "hello", app.SendOptions{AttachmentPath: "", ReplyToID: "", Mentions: nil})
	f.published.take()

	f.dispatcher.err = nil
	f.dispatcher.onRun = func(m domain.Message) {
		f.ingest.OutgoingStatus(ctx, m.ID, "remote-1", domain.StatusSent)
	}

	// The dispatcher confirms delivery before Send returns, like the real
	// Telegram connector does; Retry must hand back that confirmed copy,
	// not the pending one it gave the dispatcher, or a UI applying this
	// result after the sent notification would regress the bubble.
	retried, err := f.commands.Retry(ctx, failed.ID)
	if err != nil || retried.Status != domain.StatusSent || retried.RemoteID != "remote-1" {
		t.Fatalf("Retry = %+v, %v", retried, err)
	}

	stored, _ := f.store.Message(ctx, failed.ID)
	if stored.Status != domain.StatusSent || stored.RemoteID != "remote-1" {
		t.Errorf("stored = %+v", stored)
	}

	want := []string{app.EventMessageUpdated, app.EventMessageUpdated}
	if got := f.published.take(); !slices.Equal(got, want) {
		t.Errorf("events = %v, want %v", got, want)
	}

	if _, err := f.commands.Retry(ctx, failed.ID); !errors.Is(err, app.ErrInvalidInput) {
		t.Errorf("Retry(sent message) = %v, want ErrInvalidInput", err)
	}

	if _, err := f.commands.Retry(ctx, "missing"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("Retry(missing) = %v, want ErrNotFound", err)
	}
}

func TestMessages_LoadsOlderHistoryFromTheService(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	f.conversation(t, "chat", "Chat", domain.KindDirect)
	for _, m := range []domain.Message{
		{ID: "m50", ConversationID: "chat", RemoteID: "50", Text: "x", Created: 50},
		{ID: "m60", ConversationID: "chat", RemoteID: "60", Text: "y", Created: 60},
	} {
		if _, _, err := f.store.AddMessage(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	f.history.older = []domain.Message{
		{ID: "m30", RemoteID: "30", Text: "c", Created: 30},
		{ID: "m20", RemoteID: "20", Text: "b", Created: 20},
	}

	page, more, unavailable, err := f.commands.Messages(ctx, "chat", "m50", 10)
	if err != nil || len(page) != 2 || page[0].ID != "m20" || !more || unavailable {
		t.Fatalf("Messages before m50 = %v, more %t, unavailable %t, %v; want the two older ones, and maybe more", page, more, unavailable, err)
	}

	page, more, unavailable, err = f.commands.Messages(ctx, "chat", "m20", 10)
	if err != nil || len(page) != 0 || more || unavailable {
		t.Errorf("Messages before m20 = %v, more %t, unavailable %t, %v; want the end of history", page, more, unavailable, err)
	}

	if !slices.Equal(f.history.from, []string{"50", "20"}) {
		t.Errorf("loaded from %v, want [50 20]", f.history.from)
	}
}

func TestMessages_KeepsWhatItHasWhenTheServiceFails(t *testing.T) {
	t.Parallel()

	f := newFixture(t, false)
	f.conversation(t, "chat", "Chat", domain.KindDirect)
	f.history.err = errors.New("offline")

	page, more, unavailable, err := f.commands.Messages(t.Context(), "chat", "", 10)
	if err != nil || len(page) != 0 || more || unavailable {
		t.Errorf("Messages with the service offline = %v, %t, %t, %v; want the local page, no error and no unavailable note for an ordinary failure", page, more, unavailable, err)
	}
}

// TestMessages_ReportsHistoryUnavailableWhenTheServiceCannotBeReached
// confirms LoadOlder failing with connector.ErrHistoryUnavailable, such
// as WhatsApp's phone never answering an on-demand request, is surfaced
// as the dedicated flag rather than swallowed like any other failure:
// the page already loaded still stands, and there is still no error, but
// the UI can now tell the user older messages need the phone online.
func TestMessages_ReportsHistoryUnavailableWhenTheServiceCannotBeReached(t *testing.T) {
	t.Parallel()

	f := newFixture(t, false)
	f.conversation(t, "chat", "Chat", domain.KindDirect)
	f.history.err = connector.ErrHistoryUnavailable

	page, more, unavailable, err := f.commands.Messages(t.Context(), "chat", "", 10)
	if err != nil || len(page) != 0 || more || !unavailable {
		t.Errorf("Messages with the phone unreachable = %v, %t, %t, %v; want the local page, no error and the unavailable note set", page, more, unavailable, err)
	}
}

func TestMessages_FillsInMediaTheServiceReportedTooLateToStore(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	chat := f.conversation(t, "chat", "Chat", domain.KindDirect)
	for _, m := range []domain.Message{
		{ID: "m1", ConversationID: "chat", RemoteID: "40", Text: "[Photo]", Created: 1},
		{ID: "m2", ConversationID: "chat", RemoteID: "41", Text: "see https://x.io/a", Created: 2},
		{ID: "m3", ConversationID: "chat", RemoteID: "42", Text: "already has media", Created: 3, Media: &domain.Media{Kind: domain.MediaPhoto}},
	} {
		if _, _, err := f.store.AddMessage(ctx, m); err != nil {
			t.Fatal(err)
		}
	}

	photo := domain.Media{Kind: domain.MediaPhoto, Width: 10, Height: 10}
	link := domain.Media{Kind: domain.MediaLink, URL: "https://x.io/a"}
	f.refresher.toSend = map[string]domain.Message{
		"40": {RemoteID: "40", Text: "[Photo]", Created: 1, Media: &photo},
		"41": {RemoteID: "41", Text: "see https://x.io/a", Created: 2, Media: &link},
	}

	page, _, _, err := f.commands.Messages(ctx, chat.ID, "", 10)
	if err != nil {
		t.Fatal(err)
	}

	byID := map[string]domain.Message{}
	for _, m := range page {
		byID[m.ID] = m
	}

	if m := byID["m1"]; m.Media == nil || m.Media.Kind != domain.MediaPhoto {
		t.Errorf("m1 media = %+v, want the photo filled in", m.Media)
	}
	if m := byID["m2"]; m.Media == nil || m.Media.Kind != domain.MediaLink {
		t.Errorf("m2 media = %+v, want the link preview filled in", m.Media)
	}

	if want := [][]string{{"40", "41"}}; !slices.EqualFunc(f.refresher.asked, want, slices.Equal) {
		t.Errorf("asked to refresh %v, want [[40 41]]", f.refresher.asked)
	}

	// Looking at the same page again must not ask the service a second
	// time for messages already attempted.
	if _, _, _, err := f.commands.Messages(ctx, chat.ID, "", 10); err != nil {
		t.Fatal(err)
	}
	if len(f.refresher.asked) != 1 {
		t.Errorf("asked to refresh again: %v, want only the first attempt", f.refresher.asked)
	}
}

func TestMessages_KeepsTheStoredPageWhenRefreshingFails(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	chat := f.conversation(t, "chat", "Chat", domain.KindDirect)
	if _, _, err := f.store.AddMessage(ctx, domain.Message{ID: "m1", ConversationID: "chat", RemoteID: "40", Text: "[Photo]", Created: 1}); err != nil {
		t.Fatal(err)
	}
	f.refresher.err = errors.New("offline")

	page, more, _, err := f.commands.Messages(ctx, chat.ID, "", 10)
	if err != nil || more || len(page) != 1 || page[0].ID != "m1" || page[0].Media != nil {
		t.Fatalf("Messages with the refresher offline = %v, %t, %v; want the stored page unchanged", page, more, err)
	}
}

func TestMessages_OlderHistoryDoesNotCountAsUnread(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	chat := f.conversation(t, "chat", "Chat", domain.KindDirect)
	f.history.older = []domain.Message{
		{ID: "m30", RemoteID: "30", Text: "c", Created: 30, Status: domain.StatusReceived},
		{ID: "m20", RemoteID: "20", Text: "b", Created: 20, Status: domain.StatusReceived},
	}

	if _, _, _, err := f.commands.Messages(ctx, chat.ID, "", 10); err != nil {
		t.Fatal(err)
	}

	if got, _ := f.store.Conversation(ctx, chat.ID); got.Unread != 0 {
		t.Errorf("unread = %d after loading older history, want 0", got.Unread)
	}

	// History never bumps unread, so nothing changed for an unread event
	// to correct.
	if got := f.published.lastOf(app.EventUnreadChanged); got != nil {
		t.Errorf("published an unread total of %+v for history that never counted", got)
	}
}

// TestMessages_OlderHistoryLeavesRealUnreadAloneRegardlessOfMessageMix
// proves the fix does not depend on how many of the backfilled messages
// would, on their own fields, have looked unread: a page mixing an
// outgoing and an already-read message must leave a conversation's
// real, service-reported unread count exactly as it was. An earlier
// version of this fix undid a fixed count per message loaded, which
// over-corrected whenever the page was not all unread-looking incoming
// messages.
func TestMessages_OlderHistoryLeavesRealUnreadAloneRegardlessOfMessageMix(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	chat := f.conversation(t, "chat", "Chat", domain.KindDirect)
	f.ingest.Unread(ctx, "wa", chat.RemoteID, 5)
	f.published.take()
	f.history.older = []domain.Message{
		{ID: "m30", RemoteID: "30", Text: "sent", Created: 30, Outgoing: true, Status: domain.StatusSent},
		{ID: "m20", RemoteID: "20", Text: "already read", Created: 20, Status: domain.StatusRead},
	}

	if _, _, _, err := f.commands.Messages(ctx, chat.ID, "", 10); err != nil {
		t.Fatal(err)
	}

	if got, _ := f.store.Conversation(ctx, chat.ID); got.Unread != 5 {
		t.Errorf("unread = %d after loading history that was never unread itself, want the original 5 untouched", got.Unread)
	}
}

// TestMessages_OlderHistorySurvivesAMarkReadThatLandsWhileItIsInFlight
// reproduces opening a conversation that was never paged locally before,
// such as an old chat reached through search or "show all" that is still
// on the service's initial sync page: the UI sends messages.list and
// conversations.markRead together, and the JSON-RPC server runs requests
// concurrently, so markRead can finish while the history fetch triggered
// by messages.list is still running. History never bumps unread, so
// there is nothing left for that race to clobber; this guards against a
// fix that corrects a bump after the fact instead of never bumping.
func TestMessages_OlderHistorySurvivesAMarkReadThatLandsWhileItIsInFlight(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	chat := f.conversation(t, "chat", "Chat", domain.KindDirect)
	f.ingest.Unread(ctx, "wa", chat.RemoteID, 12)
	f.published.take()
	f.history.older = []domain.Message{
		{ID: "m30", RemoteID: "30", Text: "c", Created: 30, Status: domain.StatusReceived},
		{ID: "m20", RemoteID: "20", Text: "b", Created: 20, Status: domain.StatusReceived},
	}
	f.history.duringLoad = func() {
		if err := f.commands.MarkRead(ctx, chat.ID); err != nil {
			t.Fatal(err)
		}
	}

	if _, _, _, err := f.commands.Messages(ctx, chat.ID, "", 10); err != nil {
		t.Fatal(err)
	}

	if got, _ := f.store.Conversation(ctx, chat.ID); got.Unread != 0 {
		t.Errorf("unread = %d after a concurrent MarkRead during the fetch, want 0", got.Unread)
	}
}
