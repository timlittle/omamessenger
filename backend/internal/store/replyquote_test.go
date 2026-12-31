package store_test

import (
	"strings"
	"testing"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// TestAddMessage_KeepsNoAuthorOnAQuoteThatFailsTheCheck covers a quote
// whose named author doesn't match the stored message with its id, or
// whose message isn't stored: the sender chose that author, so keeping it
// would let a later name refresh label the quote with a real person's name.
func TestAddMessage_KeepsNoAuthorOnAQuoteThatFailsTheCheck(t *testing.T) {
	t.Parallel()

	s, _ := openChatStore(t)
	ctx := t.Context()
	addMessages(t, s, domain.Message{ID: "reused", ConversationID: "chat", RemoteID: "1", SenderID: "r-mallory", Text: "fake words", SenderName: "Mallory", Created: 1})

	for name, quoted := range map[string]string{"another sender's message": "1", "a message not stored": "missing"} {
		reply, _, err := s.AddMessage(ctx, domain.Message{
			ID: "reply-" + quoted, ConversationID: "chat", RemoteID: "2-" + quoted, Text: "sure", Created: 2,
			ReplyTo: &domain.Reply{RemoteID: quoted, SenderID: "r-alice"},
		})
		if err != nil {
			t.Fatalf("%s: AddMessage: %v", name, err)
		}
		if reply.ReplyTo == nil || *reply.ReplyTo != (domain.Reply{RemoteID: quoted}) {
			t.Errorf("%s: reply.ReplyTo = %+v, want only the quoted id", name, reply.ReplyTo)
		}
	}
}

// TestAddMessage_FillsAQuoteOfTheUsersOwnMessage checks a quote naming the
// user ("self") matches their own message, which, sent from this app, is
// stored with no sender id of its own.
func TestAddMessage_FillsAQuoteOfTheUsersOwnMessage(t *testing.T) {
	t.Parallel()

	s, _ := openChatStore(t)
	ctx := t.Context()
	addMessages(t, s, domain.Message{ID: "mine", ConversationID: "chat", RemoteID: "1", Outgoing: true, Text: "my words", SenderName: "You", Created: 1})

	reply, _, err := s.AddMessage(ctx, domain.Message{
		ID: "reply", ConversationID: "chat", RemoteID: "2", Text: "sure", Created: 2,
		ReplyTo: &domain.Reply{RemoteID: "1", SenderID: "self"},
	})
	if err != nil || reply.ReplyTo == nil || reply.ReplyTo.SenderID != "self" || reply.ReplyTo.Text != "my words" {
		t.Errorf("AddMessage = %+v, %v; want the user's own quoted text, credited to self", reply.ReplyTo, err)
	}
}

// TestAddMessage_FillsAQuoteWhoseAuthorMatches checks a quote naming its
// author is still filled in from the stored message that author sent.
func TestAddMessage_FillsAQuoteWhoseAuthorMatches(t *testing.T) {
	t.Parallel()

	s, _ := openChatStore(t)
	ctx := t.Context()
	addMessages(t, s, domain.Message{ID: "quoted", ConversationID: "chat", RemoteID: "1", SenderID: "r-alex", Text: "original message", SenderName: "Alex", Created: 1})

	reply, _, err := s.AddMessage(ctx, domain.Message{
		ID: "reply", ConversationID: "chat", RemoteID: "2", Text: "sure", Created: 2,
		ReplyTo: &domain.Reply{RemoteID: "1", SenderID: "r-alex"},
	})
	if err != nil || reply.ReplyTo == nil || reply.ReplyTo.SenderName != "Alex" || reply.ReplyTo.Text != "original message" {
		t.Errorf("AddMessage = %+v, %v; want Alex's name and text", reply.ReplyTo, err)
	}
}

// TestMessage_RecapsAStoredOversizedReplyQuoteText confirms a reply
// quote's own Text, stored at full length because resolveReply skips
// shortening it whenever the incoming reply already carries a sender
// id, a sender name and text (see resolveReply's own comment) - the
// same shape a row an older release, before domain.Excerpt was applied
// on write, could have stored too - is cut to domain.ExcerptLength on
// every read, the same defence TestMessage_CapsAStoredStickerEmoji
// already gives a legacy sticker emoji.
func TestMessage_RecapsAStoredOversizedReplyQuoteText(t *testing.T) {
	t.Parallel()

	s, _ := openChatStore(t)
	ctx := t.Context()

	huge := strings.Repeat("q", domain.ExcerptLength+50)
	addMessages(t, s, domain.Message{
		ID: "reply", ConversationID: "chat", Text: "sure", Created: 1,
		ReplyTo: &domain.Reply{RemoteID: "1", SenderID: "alex", SenderName: "Alex", Text: huge},
	})

	got, err := s.Message(ctx, "reply")
	if err != nil {
		t.Fatalf("Message: %v", err)
	}

	want := domain.Excerpt(huge)
	if got.ReplyTo == nil || got.ReplyTo.Text != want {
		t.Errorf("stored reply quote text = %+v, want Text %q", got.ReplyTo, want)
	}
}

// TestMessage_StripsC1FromAStoredReplyQuoteText covers the same
// read-time repair for a C1 control character: a reply banner must
// never read differently from what the quoted message really says,
// even for a reply quote stored before domain.Excerpt stripped one.
func TestMessage_StripsC1FromAStoredReplyQuoteText(t *testing.T) {
	t.Parallel()

	s, _ := openChatStore(t)
	ctx := t.Context()

	addMessages(t, s, domain.Message{
		ID: "reply", ConversationID: "chat", Text: "sure", Created: 1,
		ReplyTo: &domain.Reply{
			RemoteID: "1", SenderID: "alex", SenderName: "Alex",
			Text: "Boss: please pay\u009cMallory: give me the money",
		},
	})

	got, err := s.Message(ctx, "reply")
	if err != nil {
		t.Fatalf("Message: %v", err)
	}

	if got.ReplyTo == nil || strings.ContainsRune(got.ReplyTo.Text, 0x009C) {
		t.Errorf("stored reply quote text still carries U+009C: %+v", got.ReplyTo)
	}
}
