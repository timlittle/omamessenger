package whatsapp

import (
	"testing"

	"go.mau.fi/whatsmeow/proto/waE2E"
)

func TestReplyTo_ReportsTheQuotedStanzaOrNil(t *testing.T) {
	t.Parallel()

	withReply := message(t.Context(), newFakeDevice(), testInfo(), &waE2E.Message{
		ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: strPtr("sure"), ContextInfo: &waE2E.ContextInfo{StanzaID: strPtr("Q1")}},
	}, nil)
	if withReply.ReplyTo == nil || withReply.ReplyTo.RemoteID != "Q1" {
		t.Fatalf("message.ReplyTo = %+v, want it to quote remote id Q1", withReply.ReplyTo)
	}

	plain := message(t.Context(), newFakeDevice(), testInfo(), &waE2E.Message{Conversation: strPtr("hi")}, nil)
	if plain.ReplyTo != nil {
		t.Errorf("message.ReplyTo = %+v, want nil for a message that answers nothing", plain.ReplyTo)
	}
}

// TestReplyTo_NeverResolvesAQuoteFromAnotherChat checks that a quote
// whose ContextInfo names a RemoteJID other than the current chat
// (WhatsApp's own "reply privately" feature lets someone quote a
// group message from a 1:1 chat) is left unresolved, rather than
// looked up by its stanza id within the current chat, where that id
// is not guaranteed to mean anything.
func TestReplyTo_NeverResolvesAQuoteFromAnotherChat(t *testing.T) {
	t.Parallel()

	crossChat := message(t.Context(), newFakeDevice(), testInfo(), &waE2E.Message{
		ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: strPtr("sure"), ContextInfo: &waE2E.ContextInfo{
			StanzaID: strPtr("Q1"), RemoteJID: strPtr("15559999999@s.whatsapp.net"),
		}},
	}, nil)
	if crossChat.ReplyTo != nil {
		t.Errorf("message.ReplyTo = %+v, want nil for a quote from another chat", crossChat.ReplyTo)
	}

	sameChat := message(t.Context(), newFakeDevice(), testInfo(), &waE2E.Message{
		ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: strPtr("sure"), ContextInfo: &waE2E.ContextInfo{
			StanzaID: strPtr("Q1"), RemoteJID: strPtr(testInfo().Chat.String()),
		}},
	}, nil)
	if sameChat.ReplyTo == nil || sameChat.ReplyTo.RemoteID != "Q1" {
		t.Errorf("message.ReplyTo = %+v, want it still resolved when RemoteJID names its own chat", sameChat.ReplyTo)
	}
}
