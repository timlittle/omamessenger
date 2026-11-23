// sync_blocked_test.go covers syncBlocked - the initial blocked-contact
// list a sync reports, so a block made before this run, or on another
// device, starts out agreed here too. Before this, nothing ever
// reported the service's own blocked contacts in either direction.
package telegram

import (
	"slices"
	"testing"

	"github.com/gotd/td/tg"

	"github.com/timlittle/omamessenger/backend/internal/connector/connectortest"
	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// TestSyncBlocked_ReportsEachBlockedContactKnownAsAConversation confirms
// a one-page blocked list reports every blocked user this connector has
// a direct conversation for, skipping one it has none for.
func TestSyncBlocked_ReportsEachBlockedContactKnownAsAConversation(t *testing.T) {
	t.Parallel()

	f := newFakeTelegram()
	f.reply(&tg.ContactsGetBlockedRequest{}, &tg.ContactsBlocked{
		Blocked: []tg.PeerBlocked{
			{PeerID: &tg.PeerUser{UserID: 42}},
			{PeerID: &tg.PeerUser{UserID: 7}}, // no conversation known for this one
		},
	})

	var sink connectortest.Sink
	c := New(domain.Account{ID: "tg"}, "")
	c.learn("user:42:99")

	if err := c.syncBlocked(t.Context(), tg.NewClient(f), &sink); err != nil {
		t.Fatal(err)
	}

	want := []string{"blocked user:42:99 true"}
	if got := sink.Lines(); !slices.Equal(got, want) {
		t.Errorf("events = %q, want %q", got, want)
	}
}

// TestSyncBlocked_PagesThroughTheWholeList confirms a blocked list
// larger than one page is followed to its end, rather than stopping
// after the first blockedPageLimit results.
func TestSyncBlocked_PagesThroughTheWholeList(t *testing.T) {
	t.Parallel()

	f := newFakeTelegram()
	first := make([]tg.PeerBlocked, blockedPageLimit)
	for i := range first {
		first[i] = tg.PeerBlocked{PeerID: &tg.PeerUser{UserID: int64(1000 + i)}} // none known, so none reported
	}
	f.replySequence(&tg.ContactsGetBlockedRequest{},
		&tg.ContactsBlockedSlice{Count: blockedPageLimit + 1, Blocked: first},
		&tg.ContactsBlockedSlice{Count: blockedPageLimit + 1, Blocked: []tg.PeerBlocked{{PeerID: &tg.PeerUser{UserID: 42}}}},
	)

	var sink connectortest.Sink
	c := New(domain.Account{ID: "tg"}, "")
	c.learn("user:42:99")

	if err := c.syncBlocked(t.Context(), tg.NewClient(f), &sink); err != nil {
		t.Fatal(err)
	}

	want := []string{"blocked user:42:99 true"}
	if got := sink.Lines(); !slices.Equal(got, want) {
		t.Errorf("events = %q, want %q: the second page must still be fetched and reported", got, want)
	}
}

// TestSyncBlocked_SkipsASinkWithoutBlockReporter confirms this makes no
// request at all when the sink given to this run cannot keep the
// report, rather than fetching the list for nothing.
func TestSyncBlocked_SkipsASinkWithoutBlockReporter(t *testing.T) {
	t.Parallel()

	f := newFakeTelegram()
	c := New(domain.Account{ID: "tg"}, "")

	if err := c.syncBlocked(t.Context(), tg.NewClient(f), plainSink{}); err != nil {
		t.Fatal(err)
	}

	if got := f.sent(); len(got) != 0 {
		t.Errorf("requests sent = %v, want none", got)
	}
}
