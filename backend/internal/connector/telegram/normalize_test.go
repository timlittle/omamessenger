package telegram

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/gotd/td/tg"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// testEntities are a user, a basic group and a supergroup.
func testEntities() entities {
	return newEntities(
		[]tg.UserClass{&tg.User{ID: 42, AccessHash: 99, FirstName: "Nadia", LastName: "Rahman"}},
		[]tg.ChatClass{
			&tg.Chat{ID: 7, Title: "Climbing Crew", ParticipantsCount: 5},
			&tg.Channel{ID: 5, AccessHash: 3, Title: "Omarchy Users", Megagroup: true, ParticipantsCount: 2400},
		},
	)
}

func TestConversation_FromEachKindOfDialog(t *testing.T) {
	t.Parallel()

	now := time.Unix(1_800_000_000, 0)
	tests := []struct {
		name   string
		dialog *tg.Dialog
		want   domain.Conversation
	}{
		{
			"direct chat", &tg.Dialog{Peer: &tg.PeerUser{UserID: 42}},
			domain.Conversation{AccountID: "tg", RemoteID: "user:42:99", Kind: domain.KindDirect, Title: "Nadia Rahman"},
		},
		{
			"basic group", &tg.Dialog{Peer: &tg.PeerChat{ChatID: 7}},
			domain.Conversation{AccountID: "tg", RemoteID: "chat:7", Kind: domain.KindGroup, Title: "Climbing Crew", Members: 5},
		},
		{
			"muted supergroup", &tg.Dialog{
				Peer:           &tg.PeerChannel{ChannelID: 5},
				NotifySettings: tg.PeerNotifySettings{MuteUntil: int(now.Unix()) + 3600},
			},
			domain.Conversation{AccountID: "tg", RemoteID: "channel:5:3", Kind: domain.KindGroup, Title: "Omarchy Users", Members: 2400, Muted: true},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, ok := conversation("tg", tt.dialog, testEntities(), now)
			if !ok || got != tt.want {
				t.Errorf("conversation = %+v, %t; want %+v", got, ok, tt.want)
			}
		})
	}
}

func TestConversation_NeverSetsPinnedOrArchived(t *testing.T) {
	t.Parallel()

	// Pinned and archived reach the store only through Sink.Organized
	// (see listDialogs), never through the conversation a dialog
	// otherwise reports, so a later bare report can never clear them.
	now := time.Now()
	dialog := &tg.Dialog{Peer: &tg.PeerUser{UserID: 42}, Pinned: true, FolderID: archiveFolderID}

	got, ok := conversation("tg", dialog, testEntities(), now)
	if !ok || got.Pinned || got.Archived {
		t.Errorf("conversation = %+v, %t; want neither Pinned nor Archived set", got, ok)
	}
}

func TestConversation_SkipsUnknownPeers(t *testing.T) {
	t.Parallel()

	if _, ok := conversation("tg", &tg.Dialog{Peer: &tg.PeerUser{UserID: 1}}, testEntities(), time.Now()); ok {
		t.Error("a dialog with an unknown user became a conversation")
	}
}

func TestMessage_FromIncomingOutgoingAndMedia(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		msg  *tg.Message
		want domain.Message
	}{
		{
			"incoming in a group",
			&tg.Message{ID: 10, Date: 1_800_000_000, Message: "hi", PeerID: &tg.PeerChat{ChatID: 7}, FromID: &tg.PeerUser{UserID: 42}},
			domain.Message{RemoteID: "10", SenderID: "42", SenderName: "Nadia Rahman", Text: "hi", Status: domain.StatusReceived, Created: 1_800_000_000_000},
		},
		{
			"incoming direct, sender from the peer",
			&tg.Message{ID: 11, Date: 1, Message: "yo", PeerID: &tg.PeerUser{UserID: 42}},
			domain.Message{RemoteID: "11", SenderID: "42", SenderName: "Nadia Rahman", Text: "yo", Status: domain.StatusReceived, Created: 1000},
		},
		{
			"outgoing",
			&tg.Message{ID: 12, Date: 2, Out: true, Message: "back", PeerID: &tg.PeerUser{UserID: 42}},
			domain.Message{RemoteID: "12", SenderID: "self", SenderName: "You", Text: "back", Outgoing: true, Status: domain.StatusSent, Created: 2000},
		},
		{
			"photo with no caption",
			&tg.Message{ID: 13, Date: 3, Media: &tg.MessageMediaPhoto{}, PeerID: &tg.PeerUser{UserID: 42}},
			domain.Message{RemoteID: "13", SenderID: "42", SenderName: "Nadia Rahman", Text: "[Photo]", Status: domain.StatusReceived, Created: 3000},
		},
		{
			// A supergroup message posted under a channel's own identity
			// (a member posting as their channel, an anonymous admin, or
			// a linked channel's auto-forward) must keep a stable,
			// non-empty sender id: an empty one would group it with
			// whoever posts next (see Timeline.sameAuthor).
			"posted under a channel's own identity",
			&tg.Message{ID: 14, Date: 4, Message: "we moved", PeerID: &tg.PeerChannel{ChannelID: 5}, FromID: &tg.PeerChannel{ChannelID: 5}},
			domain.Message{RemoteID: "14", SenderID: "channel:5", SenderName: "Omarchy Users", Text: "we moved", Status: domain.StatusReceived, Created: 4000},
		},
		{
			"posted under a channel with no matching entity",
			&tg.Message{ID: 15, Date: 5, Message: "hi", PeerID: &tg.PeerChannel{ChannelID: 5}, FromID: &tg.PeerChannel{ChannelID: 999}},
			domain.Message{RemoteID: "15", SenderID: "channel:999", SenderName: unknownChannelName, Text: "hi", Status: domain.StatusReceived, Created: 5000},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := message(tt.msg, testEntities(), 0); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("message = %+v\nwant      %+v", got, tt.want)
			}
		})
	}
}

// TestMessage_ReportsADisappearingPeriod checks that TTLPeriod, which
// Telegram's own documentation says counts from the message's date
// regardless of whether it was read, is carried for the sweeper to act
// on, and that an ordinary message carries none.
func TestMessage_ReportsADisappearingPeriod(t *testing.T) {
	t.Parallel()

	disappearing := message(&tg.Message{ID: 1, Date: 1000, Message: "hi", TTLPeriod: 86400, PeerID: &tg.PeerUser{UserID: 42}}, testEntities(), 0)
	if disappearing.ExpireAfter != 86400 {
		t.Errorf("message.ExpireAfter = %d, want 86400", disappearing.ExpireAfter)
	}

	plain := message(&tg.Message{ID: 2, Date: 1000, Message: "hi", PeerID: &tg.PeerUser{UserID: 42}}, testEntities(), 0)
	if plain.ExpireAfter != 0 {
		t.Errorf("message.ExpireAfter = %d, want 0 for a message with no disappearing timer", plain.ExpireAfter)
	}
}

// TestMessage_SelfDestructingMediaIsNeverDownloaded checks that a
// self-destructing photo, video or voice note - Telegram's closest
// match to WhatsApp's view-once media - is reported with no media at
// all and a placeholder naming what it was.
func TestMessage_SelfDestructingMediaIsNeverDownloaded(t *testing.T) {
	t.Parallel()

	voiceDoc := &tg.Document{Attributes: []tg.DocumentAttributeClass{&tg.DocumentAttributeAudio{Voice: true}}}
	videoDoc := &tg.Document{Attributes: []tg.DocumentAttributeClass{&tg.DocumentAttributeVideo{}}}

	tests := []struct {
		name  string
		media tg.MessageMediaClass
		want  string
	}{
		{"photo", &tg.MessageMediaPhoto{TTLSeconds: 10}, "View-once photo: open it on your phone"},
		{"video document", &tg.MessageMediaDocument{TTLSeconds: 10, Document: videoDoc}, "View-once video: open it on your phone"},
		{"voice document", &tg.MessageMediaDocument{TTLSeconds: 10, Document: voiceDoc}, "View-once voice note: open it on your phone"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := message(&tg.Message{ID: 1, Date: 1000, Media: tt.media, PeerID: &tg.PeerUser{UserID: 42}}, testEntities(), 0)
			if !got.ViewOnce || got.Media != nil || got.Text != tt.want {
				t.Errorf("message = ViewOnce=%t Media=%+v Text=%q, want ViewOnce, no media, %q",
					got.ViewOnce, got.Media, got.Text, tt.want)
			}
		})
	}

	// A photo without TTLSeconds set is reported as usual, not view-once.
	ordinary := message(&tg.Message{ID: 2, Date: 1000, Media: &tg.MessageMediaPhoto{}, PeerID: &tg.PeerUser{UserID: 42}}, testEntities(), 0)
	if ordinary.ViewOnce || ordinary.Text != "[Photo]" {
		t.Errorf("message = ViewOnce=%t Text=%q, want an ordinary photo", ordinary.ViewOnce, ordinary.Text)
	}
}

func TestReactions_SkipsCustomEmojiAndMarksMine(t *testing.T) {
	t.Parallel()

	mr := tg.MessageReactions{Results: []tg.ReactionCount{
		{Reaction: &tg.ReactionEmoji{Emoticon: "👍"}, Count: 3},
		{Reaction: &tg.ReactionEmoji{Emoticon: "❤️"}, Count: 1, Flags: 1, ChosenOrder: 1},
		{Reaction: &tg.ReactionCustomEmoji{DocumentID: 7}, Count: 1},
	}}

	want := []domain.Reaction{
		{Emoji: "👍", Count: 3},
		{Emoji: "❤️", Count: 1, Mine: true},
	}

	if got := reactions(mr); !reflect.DeepEqual(got, want) {
		t.Errorf("reactions = %+v, want %+v", got, want)
	}
}

func TestReactions_NoneGivesNoReactions(t *testing.T) {
	t.Parallel()

	if got := reactions(tg.MessageReactions{}); got != nil {
		t.Errorf("reactions(none) = %+v, want nil", got)
	}
}

func TestMessage_ReportsTheMessageItReplies(t *testing.T) {
	t.Parallel()

	header := &tg.MessageReplyHeader{}
	header.SetReplyToMsgID(7)
	withReply := &tg.Message{ID: 20, Date: 1, Message: "sure", PeerID: &tg.PeerUser{UserID: 42}, ReplyTo: header}

	got := message(withReply, testEntities(), 0)
	if got.ReplyTo == nil || got.ReplyTo.RemoteID != "7" {
		t.Fatalf("message.ReplyTo = %+v, want it to quote remote id 7", got.ReplyTo)
	}

	plain := message(&tg.Message{ID: 21, Date: 1, Message: "hi", PeerID: &tg.PeerUser{UserID: 42}}, testEntities(), 0)
	if plain.ReplyTo != nil {
		t.Errorf("message.ReplyTo = %+v, want nil for a message that answers nothing", plain.ReplyTo)
	}
}

// TestMessage_NeverResolvesAReplyToAnotherChat checks that a reply
// header naming a different peer than the message's own chat is left
// unresolved: Telegram's message ids are only unique within one chat,
// so following such a header's id into this chat's own history would
// quote whichever local message happens to share that number, under
// the wrong sender's name.
func TestMessage_NeverResolvesAReplyToAnotherChat(t *testing.T) {
	t.Parallel()

	crossChat := &tg.MessageReplyHeader{}
	crossChat.SetReplyToMsgID(7)
	crossChat.SetReplyToPeerID(&tg.PeerUser{UserID: 99})
	withCrossChatReply := &tg.Message{ID: 20, Date: 1, Message: "sure", PeerID: &tg.PeerUser{UserID: 42}, ReplyTo: crossChat}

	got := message(withCrossChatReply, testEntities(), 0)
	if got.ReplyTo != nil {
		t.Errorf("message.ReplyTo = %+v, want nil for a reply to another chat's message", got.ReplyTo)
	}

	sameChat := &tg.MessageReplyHeader{}
	sameChat.SetReplyToMsgID(7)
	sameChat.SetReplyToPeerID(&tg.PeerUser{UserID: 42})
	withSameChatReply := &tg.Message{ID: 21, Date: 1, Message: "sure", PeerID: &tg.PeerUser{UserID: 42}, ReplyTo: sameChat}

	got = message(withSameChatReply, testEntities(), 0)
	if got.ReplyTo == nil || got.ReplyTo.RemoteID != "7" {
		t.Errorf("message.ReplyTo = %+v, want it still resolved for a reply naming its own chat", got.ReplyTo)
	}
}

// TestUserName_FallsBackSensibly confirms userName's name for each
// shape of user this connector can be given.
func TestUserName_FallsBackSensibly(t *testing.T) {
	t.Parallel()

	tests := map[string]*tg.User{
		"Ada":            {FirstName: "Ada"},
		"@ada":           {Username: "ada"},
		"Telegram user":  {},
		"Ada Lovelace":   {FirstName: "Ada", LastName: "Lovelace"},
		"Saved Messages": {Self: true, FirstName: "Me"},
	}

	for want, u := range tests {
		if name := userName(u); name != want {
			t.Errorf("userName(%+v) = %q, want %q", u, name, want)
		}
	}
}

// TestContact_NamesTheUser confirms contact names a user the same way
// userName does: contact's only caller is syncContacts, fed
// exclusively from Telegram's own contacts.getContacts.
func TestContact_NamesTheUser(t *testing.T) {
	t.Parallel()

	got := contact("tg", &tg.User{ID: 42, AccessHash: 99, FirstName: "Priya"})
	want := domain.Contact{
		AccountID: "tg",
		RemoteID:  remoteID(&tg.InputPeerUser{UserID: 42, AccessHash: 99}),
		Name:      "Priya",
	}
	if got != want {
		t.Errorf("contact(...) = %+v, want %+v", got, want)
	}
}

func TestOwnName_IsThePersonNotTheirSavedMessages(t *testing.T) {
	t.Parallel()

	if name := ownName(&tg.User{Self: true, FirstName: "Tim"}); name != "Tim" {
		t.Errorf("ownName = %q, want Tim", name)
	}
}

// FuzzMessage checks that message never panics on a message Telegram
// sends, whatever its id, date, text or outgoing flag, and always returns
// some text, since every stored message needs one.
func FuzzMessage(f *testing.F) {
	f.Add(10, "hi", false, 1_800_000_000)
	f.Add(12, "", true, 2)
	f.Add(13, "  ", false, 3)

	f.Fuzz(func(t *testing.T, id int, text string, out bool, date int) {
		msg := &tg.Message{ID: id, Date: date, Message: text, Out: out, PeerID: &tg.PeerUser{UserID: 42}}
		got := message(msg, testEntities(), 0)
		if got.Text == "" {
			t.Errorf("message(%+v) produced no text", msg)
		}
	})
}

// FuzzMessageText checks that messageText never panics on a message's raw
// text and passes real text through unchanged.
func FuzzMessageText(f *testing.F) {
	for _, text := range []string{"", " ", "hello", "  multi\nline  ", "emoji 👍"} {
		f.Add(text)
	}

	f.Fuzz(func(t *testing.T, text string) {
		got := messageText(&tg.Message{Message: text})
		if strings.TrimSpace(text) != "" && got != text {
			t.Errorf("messageText(%q) = %q, want it unchanged", text, got)
		}
	})
}

func TestMessageText_LabelsMediaWithoutACaption(t *testing.T) {
	t.Parallel()

	tests := []struct {
		media tg.MessageMediaClass
		want  string
	}{
		{&tg.MessageMediaDocument{}, "[File]"},
		{&tg.MessageMediaGeo{}, "[Location]"},
		{&tg.MessageMediaVenue{}, "[Location]"},
		{&tg.MessageMediaContact{}, "[Contact]"},
		{&tg.MessageMediaPoll{}, "[Poll]"},
		{nil, "[Message]"},
	}

	for _, tt := range tests {
		if got := messageText(&tg.Message{Message: " ", Media: tt.media}); got != tt.want {
			t.Errorf("messageText(%T) = %q, want %q", tt.media, got, tt.want)
		}
	}
}
