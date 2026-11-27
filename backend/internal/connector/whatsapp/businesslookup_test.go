package whatsapp

// Tests for businesslookup.go: a direct chat nothing else names gets
// asked about once, in the background, and the answer (or lack of one)
// never blocks the event-handling path that found the gap.

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"testing"
	"testing/synctest"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/proto/waHistorySync"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	"github.com/timlittle/omamessenger/backend/internal/connector/connectortest"
	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// verifiedBusinessNames reports the scripted names, or blocks on ctx
// when businessBlocks is set, as a real request that never gets an
// answer does (mirrors sendMessage's own fake, in helpers_test.go).
func (d *fakeDevice) verifiedBusinessNames(ctx context.Context, jids []types.JID) (map[types.JID]string, error) {
	d.mu.Lock()
	d.businessCalls = append(d.businessCalls, slices.Clone(jids))
	blocks, names, err := d.businessBlocks, d.businessNames, d.businessErr
	d.mu.Unlock()

	if blocks {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, err
	}

	result := make(map[types.JID]string, len(jids))
	for _, jid := range jids {
		if name, ok := names[jid.String()]; ok && name != "" {
			result[jid] = name
		}
	}

	return result, nil
}

// unnamedDirectConversation is a minimal synced direct conversation for
// a chat named by nothing: no contact, cached name, business name or
// push name, which history sync leaves this connector to resolve
// through a business-name lookup.
func unnamedDirectConversation(id string) *waHistorySync.Conversation {
	return &waHistorySync.Conversation{
		ID:       strPtr(id),
		Messages: []*waHistorySync.HistorySyncMsg{historyMsg("H1", "hi", false)},
	}
}

// TestHandleHistorySync_LooksUpAnUnnamedDirectChatsVerifiedName checks
// that a direct chat history sync leaves with nothing better than a
// phone number for a title picks up a business's verified name from a
// direct lookup, the same way a live events.BusinessName retitles it.
func TestHandleHistorySync_LooksUpAnUnnamedDirectChatsVerifiedName(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := New(domain.Account{ID: "wa"}, t.TempDir())
		dev, media := newFakeDevice(), newTestMediaStore(t)
		phone := types.NewJID("15559876543", types.DefaultUserServer)
		dev.businessNames = map[string]string{phone.String(): "Acme Shop"}
		var sink connectortest.Sink

		e := historySyncEvent(unnamedDirectConversation("15559876543@s.whatsapp.net"))
		c.handleHistorySync(t.Context(), &sink, dev, media, e)
		synctest.Wait()

		conv, ok := sink.ConversationFor("15559876543@s.whatsapp.net")
		if !ok || conv.Title != "Acme Shop" {
			t.Errorf("conversation = %+v, ok=%v, want it retitled with the verified business name", conv, ok)
		}
		if len(dev.businessCalls) != 1 || len(dev.businessCalls[0]) != 1 {
			t.Errorf("businessCalls = %v, want exactly one request for exactly one chat", dev.businessCalls)
		}
	})
}

// TestResolveDirectTitle_NeverLooksUpAChatAlreadyNamed checks that a
// chat already named by a saved contact, a cached name, a synced
// business name or a push name is never asked about: the lookup is
// only for a chat nothing else names at all.
func TestResolveDirectTitle_NeverLooksUpAChatAlreadyNamed(t *testing.T) {
	jid := types.NewJID("15551112222", types.DefaultUserServer)

	tests := []struct {
		name         string
		dev          *fakeDevice
		pushName     string
		businessName string
	}{
		{"saved contact", &fakeDevice{contactNames: map[string]string{jid.String(): "Laura"}}, "", ""},
		{"synced business name", &fakeDevice{}, "", "Acme Shop"},
		{"synced push name", &fakeDevice{}, "Laura", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := New(domain.Account{ID: "wa"}, t.TempDir())
				media := newTestMediaStore(t)
				var sink connectortest.Sink

				c.resolveDirectTitle(t.Context(), syncSource{dev: tt.dev, media: media, sink: &sink}, jid, tt.pushName, tt.businessName)
				c.flushBusinessLookups(t.Context(), &sink, tt.dev, media)
				synctest.Wait()

				if len(tt.dev.businessCalls) != 0 {
					t.Errorf("businessCalls = %v, want none for a chat already named", tt.dev.businessCalls)
				}
			})
		})
	}
}

// TestLookupBusinessNameBatch_FailureLeavesThePhoneTitleAndNeverRetries
// checks that a lookup failure leaves a chat's phone-number title
// alone, and that queueBusinessLookup never asks about the same chat
// again afterwards.
func TestLookupBusinessNameBatch_FailureLeavesThePhoneTitleAndNeverRetries(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := New(domain.Account{ID: "wa"}, t.TempDir())
		dev, media := newFakeDevice(), newTestMediaStore(t)
		dev.businessErr = errors.New("unreachable")
		var sink connectortest.Sink
		jid := types.NewJID("15553334444", types.DefaultUserServer)

		title := c.resolveDirectTitle(t.Context(), syncSource{dev: dev, media: media, sink: &sink}, jid, "", "")
		c.flushBusinessLookups(t.Context(), &sink, dev, media)
		synctest.Wait()

		if title != "+15553334444" {
			t.Fatalf("resolveDirectTitle = %q, want the phone-number fallback", title)
		}

		// Asking again for the same chat must not queue a second lookup.
		c.resolveDirectTitle(t.Context(), syncSource{dev: dev, media: media, sink: &sink}, jid, "", "")
		c.flushBusinessLookups(t.Context(), &sink, dev, media)
		synctest.Wait()

		if len(dev.businessCalls) != 1 {
			t.Errorf("businessCalls = %d, want exactly one, never retried this run", len(dev.businessCalls))
		}
	})
}

// TestLookupBusinessNames_SplitsBatchesAtTheLimit checks that more than
// businessNameBatchSize queued chats are asked about in more than one
// request, each within the limit.
func TestLookupBusinessNames_SplitsBatchesAtTheLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := New(domain.Account{ID: "wa"}, t.TempDir())
		dev, media := newFakeDevice(), newTestMediaStore(t)
		var sink connectortest.Sink

		for i := range businessNameBatchSize + 1 {
			jid := types.NewJID("1555000"+strconv.Itoa(i), types.DefaultUserServer)
			c.queueBusinessLookup(jid, jid.String())
		}
		c.flushBusinessLookups(t.Context(), &sink, dev, media)
		synctest.Wait()

		if len(dev.businessCalls) != 2 {
			t.Fatalf("businessCalls = %d requests, want 2", len(dev.businessCalls))
		}
		sizes := []int{len(dev.businessCalls[0]), len(dev.businessCalls[1])}
		slices.Sort(sizes)
		if sizes[0] != 1 || sizes[1] != businessNameBatchSize {
			t.Errorf("batch sizes = %v, want [1 %d]", sizes, businessNameBatchSize)
		}
	})
}

// TestLookupBusinessNames_NeverBlocksTheCaller checks that a lookup
// which never gets an answer still lets handleHistorySync return
// immediately: the request itself runs on its own goroutine, bounded by
// businessNameLookupTimeout, which synctest's fake clock fast-forwards
// through once nothing else is runnable.
func TestLookupBusinessNames_NeverBlocksTheCaller(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := New(domain.Account{ID: "wa"}, t.TempDir())
		dev, media := newFakeDevice(), newTestMediaStore(t)
		dev.businessBlocks = true
		var sink connectortest.Sink

		e := historySyncEvent(unnamedDirectConversation("15555556666@s.whatsapp.net"))
		c.handleHistorySync(t.Context(), &sink, dev, media, e) // must return without waiting on dev
		synctest.Wait()

		if len(dev.businessCalls) != 1 {
			t.Fatalf("businessCalls = %d, want exactly one bounded request even though it never answered", len(dev.businessCalls))
		}

		conv, ok := sink.ConversationFor("15555556666@s.whatsapp.net")
		if !ok {
			t.Fatal("conversation never reported at all")
		}
		if conv.Title != "+15555556666" {
			t.Errorf("title = %q, want the phone-number fallback left alone after a timed-out lookup", conv.Title)
		}
	})
}

// TestHandleMessage_LooksUpANewUnnamedDirectChatsVerifiedName checks the
// live path asks about a new unnamed direct chat exactly once, however
// many messages it gets. The lookup's retitle runs on its own goroutine
// (see flushBusinessLookups), tracked by synctest.Wait only through
// sync primitives it recognises - never through a disk file's own
// locking - so this test needs the in-memory media store, not
// handlerMediaFixture's on-disk one, or the retitle can still be
// mid-flight when Wait returns and the assertion below reads a stale
// title.
func TestHandleMessage_LooksUpANewUnnamedDirectChatsVerifiedName(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := New(domain.Account{ID: "wa"}, t.TempDir())
		dev := newFakeDevice()
		media, err := newInMemoryMediaStore(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = media.close() })
		sink := &connectortest.Sink{}
		dev.businessNames = map[string]string{"15551234567@s.whatsapp.net": "Acme Shop"}

		info := liveInfo()
		info.IsFromMe, info.PushName = true, ""
		c.handleMessage(t.Context(), sink, dev, media, &events.Message{Info: info, Message: &waE2E.Message{Conversation: strPtr("hi")}})
		synctest.Wait()
		c.handleMessage(t.Context(), sink, dev, media, &events.Message{Info: info, Message: &waE2E.Message{Conversation: strPtr("again")}})
		synctest.Wait()

		conv, ok := sink.ConversationFor("15551234567@s.whatsapp.net")
		if !ok || conv.Title != "Acme Shop" {
			t.Errorf("conversation = %+v, ok=%v, want it retitled with the verified business name", conv, ok)
		}
		if len(dev.businessCalls) != 1 {
			t.Errorf("businessCalls = %d across two messages, want exactly one", len(dev.businessCalls))
		}
	})
}

// TestHandleHistorySync_NeverLooksUpAGroupTheSelfChatOrWhatsApp checks a
// group, the account's own chat and WhatsApp's own account are never
// asked about.
func TestHandleHistorySync_NeverLooksUpAGroupTheSelfChatOrWhatsApp(t *testing.T) {
	self := types.NewJID("15557778888", types.DefaultUserServer)
	group := types.NewJID("12345-1600000000", types.GroupServer)

	tests := []struct {
		name string
		conv *waHistorySync.Conversation
	}{
		{"a group", &waHistorySync.Conversation{ID: strPtr(group.String()), DisplayName: strPtr("Climbing Crew")}},
		{"the account's own chat", unnamedDirectConversation(self.String())},
		{"WhatsApp's own account", unnamedDirectConversation("0@s.whatsapp.net")},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c, dev, sink, media := handlerMediaFixture(t)
				dev.selfJID = self

				c.handleHistorySync(t.Context(), sink, dev, media, historySyncEvent(tt.conv))
				synctest.Wait()

				if len(dev.businessCalls) != 0 {
					t.Errorf("businessCalls = %v, want none", dev.businessCalls)
				}
			})
		})
	}
}
