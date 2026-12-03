package whatsapp

// reply_test.go checks that Send renders a proper quote once the quoted
// message's sender is known locally, and still falls back to the
// stanza id alone when it is not; TestSend_QuotesAReplyByStanzaIDAlone
// in send_test.go already covers the plain fallback with no media store
// at all.

import (
	"testing"

	"go.mau.fi/whatsmeow/types"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

func TestSend_QuotesWithParticipantAndTextInAGroup(t *testing.T) {
	t.Parallel()

	dev, _, c, media := connectedMediaFixture(t)

	sender := types.NewJID("15557654321", types.DefaultUserServer)
	if err := media.putMessageKey(t.Context(), groupChat.RemoteID, "quoted-1", messageKey{senderID: remoteID(sender), fromMe: false, timestamp: 1000}); err != nil {
		t.Fatal(err)
	}

	m := domain.Message{ID: "local-1", Text: "sure", ReplyTo: &domain.Reply{RemoteID: "quoted-1", SenderName: "Nadia", Text: "see you at six"}}
	if err := c.Send(t.Context(), groupChat, m); err != nil {
		t.Fatal(err)
	}

	ctx := dev.sent[0].msg.GetExtendedTextMessage().GetContextInfo()
	if ctx.GetStanzaID() != "quoted-1" {
		t.Fatalf("stanza id = %q, want quoted-1", ctx.GetStanzaID())
	}
	if ctx.GetParticipant() != remoteID(sender) {
		t.Errorf("participant = %q, want the quoted message's sender", ctx.GetParticipant())
	}
	if ctx.GetQuotedMessage().GetConversation() != "see you at six" {
		t.Errorf("quoted message = %q, want the reply's stored text", ctx.GetQuotedMessage().GetConversation())
	}
}

func TestSend_QuotesInADirectChatWithoutAParticipant(t *testing.T) {
	t.Parallel()

	dev, _, c, media := connectedMediaFixture(t)

	if err := media.putMessageKey(t.Context(), directChat.RemoteID, "quoted-2", messageKey{senderID: remoteID(directPeer), fromMe: false, timestamp: 1000}); err != nil {
		t.Fatal(err)
	}

	m := domain.Message{ID: "local-2", Text: "sure", ReplyTo: &domain.Reply{RemoteID: "quoted-2", Text: "lunch?"}}
	if err := c.Send(t.Context(), directChat, m); err != nil {
		t.Fatal(err)
	}

	ctx := dev.sent[0].msg.GetExtendedTextMessage().GetContextInfo()
	if ctx.GetParticipant() != "" {
		t.Errorf("participant = %q, want none in a direct chat", ctx.GetParticipant())
	}
	if ctx.GetQuotedMessage().GetConversation() != "lunch?" {
		t.Errorf("quoted message = %q, want the reply's stored text", ctx.GetQuotedMessage().GetConversation())
	}
}

// TestSend_QuotesWithTheAppsSenderOverAPoisonedKey confirms a reply's
// quote credits the group member the app itself stored as the quoted
// message's sender, not a stale cached one left behind by a reused
// message id (see docs/decisions.md).
func TestSend_QuotesWithTheAppsSenderOverAPoisonedKey(t *testing.T) {
	t.Parallel()

	dev, _, c, media := connectedMediaFixture(t)

	mallory := types.NewJID("15557654321", types.DefaultUserServer)
	alice := types.NewJID("15551112222", types.DefaultUserServer)
	if err := media.putMessageKey(t.Context(), groupChat.RemoteID, "quoted-6", messageKey{senderID: remoteID(mallory), fromMe: false, timestamp: 1000}); err != nil {
		t.Fatal(err)
	}

	m := domain.Message{ID: "local-6", Text: "sure", ReplyTo: &domain.Reply{RemoteID: "quoted-6", SenderID: remoteID(alice), Text: "see you at six"}}
	if err := c.Send(t.Context(), groupChat, m); err != nil {
		t.Fatal(err)
	}

	ctx := dev.sent[0].msg.GetExtendedTextMessage().GetContextInfo()
	if ctx.GetParticipant() != remoteID(alice) {
		t.Errorf("participant = %q, want the app's own sender %q, not the cached one", ctx.GetParticipant(), remoteID(alice))
	}
	if ctx.GetQuotedMessage().GetConversation() != "see you at six" {
		t.Errorf("quoted message = %q, want it still attached since the app gave a usable sender", ctx.GetQuotedMessage().GetConversation())
	}
}

// TestSend_OmitsTheQuoteWhenTheAppsSenderIsAmbiguous confirms a reply
// drops both the participant and the cached quote text, rather than
// guess, when the app recorded the quoted message as one of this
// account's own but the cached key disagrees: neither side gives a JID
// to credit it to, so showing the wrong author is worse than showing
// none. The stanza id alone still threads the reply correctly.
func TestSend_OmitsTheQuoteWhenTheAppsSenderIsAmbiguous(t *testing.T) {
	t.Parallel()

	dev, _, c, media := connectedMediaFixture(t)

	mallory := types.NewJID("15557654321", types.DefaultUserServer)
	if err := media.putMessageKey(t.Context(), groupChat.RemoteID, "quoted-7", messageKey{senderID: remoteID(mallory), fromMe: false, timestamp: 1000}); err != nil {
		t.Fatal(err)
	}

	m := domain.Message{ID: "local-7", Text: "sure", ReplyTo: &domain.Reply{RemoteID: "quoted-7", SenderID: "self", Text: "see you at six"}}
	if err := c.Send(t.Context(), groupChat, m); err != nil {
		t.Fatal(err)
	}

	ctx := dev.sent[0].msg.GetExtendedTextMessage().GetContextInfo()
	if ctx.GetStanzaID() != "quoted-7" {
		t.Fatalf("stanza id = %q, want quoted-7 kept so the reply still threads", ctx.GetStanzaID())
	}
	if ctx.GetParticipant() != "" || ctx.GetQuotedMessage() != nil {
		t.Errorf("context = %+v, want no participant or quoted text for an ambiguous sender", ctx)
	}
}

// TestSend_QuotesOwnMessageMatchingTheCachedKey confirms a reply to
// this account's own message, where the app and the cache agree, still
// sets no participant and keeps the quoted text, the ordinary case.
func TestSend_QuotesOwnMessageMatchingTheCachedKey(t *testing.T) {
	t.Parallel()

	dev, _, c, media := connectedMediaFixture(t)

	if err := media.putMessageKey(t.Context(), groupChat.RemoteID, "quoted-8", messageKey{fromMe: true, timestamp: 1000}); err != nil {
		t.Fatal(err)
	}

	m := domain.Message{ID: "local-8", Text: "sure", ReplyTo: &domain.Reply{RemoteID: "quoted-8", SenderID: "self", Text: "see you at six"}}
	if err := c.Send(t.Context(), groupChat, m); err != nil {
		t.Fatal(err)
	}

	ctx := dev.sent[0].msg.GetExtendedTextMessage().GetContextInfo()
	if ctx.GetParticipant() != "" {
		t.Errorf("participant = %q, want none for our own message", ctx.GetParticipant())
	}
	if ctx.GetQuotedMessage().GetConversation() != "see you at six" {
		t.Errorf("quoted message = %q, want it kept when the app and cache agree", ctx.GetQuotedMessage().GetConversation())
	}
}

func TestSend_QuotesByStanzaIDAloneWhenTheQuoteIsNotRecorded(t *testing.T) {
	t.Parallel()

	dev, _, c, _ := connectedMediaFixture(t)

	m := domain.Message{ID: "local-3", Text: "sure", ReplyTo: &domain.Reply{RemoteID: "quoted-3", Text: "lunch?"}}
	if err := c.Send(t.Context(), directChat, m); err != nil {
		t.Fatal(err)
	}

	ctx := dev.sent[0].msg.GetExtendedTextMessage().GetContextInfo()
	if ctx.GetStanzaID() != "quoted-3" {
		t.Fatalf("stanza id = %q, want quoted-3", ctx.GetStanzaID())
	}
	if ctx.GetParticipant() != "" || ctx.GetQuotedMessage() != nil {
		t.Errorf("context = %+v, want no participant or quoted message for an unrecorded quote", ctx)
	}
}

// TestSend_SetsExpirationOnAQuotedReplyInADisappearingChat checks that
// a reply's ContextInfo carries both the quote and the chat's own
// disappearing timer at once.
func TestSend_SetsExpirationOnAQuotedReplyInADisappearingChat(t *testing.T) {
	t.Parallel()

	dev, _, c, _ := connectedMediaFixture(t)

	m := domain.Message{ID: "local-5", Text: "sure", ExpireAfter: 86400, ReplyTo: &domain.Reply{RemoteID: "quoted-5"}}
	if err := c.Send(t.Context(), directChat, m); err != nil {
		t.Fatal(err)
	}

	ctx := dev.sent[0].msg.GetExtendedTextMessage().GetContextInfo()
	if ctx.GetStanzaID() != "quoted-5" || ctx.GetExpiration() != 86400 {
		t.Errorf("context = %+v, want the quote and the expiration both set", ctx)
	}
}

func TestSend_RecordsItsOwnMessageKeyAsFromMe(t *testing.T) {
	t.Parallel()

	dev, _, c, media := connectedMediaFixture(t)
	dev.nextMessageID = "wire-1"

	if err := c.Send(t.Context(), directChat, domain.Message{ID: "local-4", Text: "hi"}); err != nil {
		t.Fatal(err)
	}

	key, found, err := media.messageKeyFor(t.Context(), directChat.RemoteID, "wire-1")
	if err != nil || !found || !key.fromMe {
		t.Errorf("messageKeyFor = %+v found=%v err=%v, want a fromMe key saved for the sent message", key, found, err)
	}
}
