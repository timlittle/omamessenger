package domain_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// TestEncodedSize_MatchesWhatJSONRPCPutsOnTheWire checks EncodedSize
// escapes "<" the way json.Marshal does, since that is the call
// jsonrpc2's own Response.SetResult and Request.SetParams make before
// the connection's stream ever sees the bytes: measuring with escaping
// off undercounts a reply by up to sixfold.
func TestEncodedSize_MatchesWhatJSONRPCPutsOnTheWire(t *testing.T) {
	v := struct {
		Text string `json:"text"`
	}{Text: "<"}

	size, err := domain.EncodedSize(v)
	if err != nil {
		t.Fatalf("EncodedSize: %v", err)
	}

	want, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	if size != len(want) {
		t.Fatalf("EncodedSize(%q) = %d bytes, want %d (same as json.Marshal, escaped)", "<", size, len(want))
	}

	// A test that only compared the two sizes could still pass if
	// EncodedSize happened to produce the same length through some
	// other, unescaped encoding; confirm the bytes are actually bigger
	// than the unescaped form this finding is about.
	plain := len(`{"text":"` + "<" + `"}`)
	if size <= plain {
		t.Fatalf("EncodedSize(%q) = %d bytes, want more than the %d unescaped bytes", "<", size, plain)
	}
}

// TestEncodedSize_ReportsAnUnmarshalableValue checks the error path:
// a type json cannot encode at all, such as a bare channel, is
// reported rather than silently sized as zero.
func TestEncodedSize_ReportsAnUnmarshalableValue(t *testing.T) {
	if _, err := domain.EncodedSize(make(chan int)); err == nil {
		t.Fatalf("EncodedSize(chan) = nil error, want one")
	}
}

// TestTrimMessagesToBudget_KeepsAnEmptyOrSinglePageUnchanged checks
// the degenerate cases below two messages are never cut: there is
// nothing to drop and still keep one.
func TestTrimMessagesToBudget_KeepsAnEmptyOrSinglePageUnchanged(t *testing.T) {
	if trimmed, cut := domain.TrimMessagesToBudget(nil, 10); cut || len(trimmed) != 0 {
		t.Fatalf("TrimMessagesToBudget(nil) = %v, %t", trimmed, cut)
	}

	one := []domain.Message{{ID: "a", Text: strings.Repeat("x", 10_000)}}
	if trimmed, cut := domain.TrimMessagesToBudget(one, 10); cut || len(trimmed) != 1 {
		t.Fatalf("TrimMessagesToBudget(one oversized message) = %v, %t, want it kept whole", trimmed, cut)
	}
}

// TestTrimMessagesToBudget_KeepsAnUnderBudgetPageWhole checks a page
// that already fits under maxBytes is returned unchanged, with cut
// false.
func TestTrimMessagesToBudget_KeepsAnUnderBudgetPageWhole(t *testing.T) {
	page := []domain.Message{{ID: "a", Text: "hi"}, {ID: "b", Text: "there"}}

	trimmed, cut := domain.TrimMessagesToBudget(page, 1<<20)
	if cut {
		t.Fatalf("cut = true, want false for a page well under budget")
	}
	if len(trimmed) != len(page) {
		t.Fatalf("trimmed to %d messages, want all %d kept", len(trimmed), len(page))
	}
}

// TestTrimMessagesToBudget_DropsOldestMessagesFirst checks a page over
// budget is cut down from its oldest (first) end, keeping the newest
// messages, which is what the caller's own cursor paging relies on.
func TestTrimMessagesToBudget_DropsOldestMessagesFirst(t *testing.T) {
	big := strings.Repeat("x", 100)
	page := make([]domain.Message, 10)
	for i := range page {
		page[i] = domain.Message{ID: string(rune('a' + i)), Text: big}
	}

	trimmed, cut := domain.TrimMessagesToBudget(page, 400)
	if !cut {
		t.Fatalf("cut = false, want true for a page well over budget")
	}
	if len(trimmed) == 0 || len(trimmed) >= len(page) {
		t.Fatalf("trimmed to %d of %d messages, want a strictly smaller, non-empty page", len(trimmed), len(page))
	}
	if trimmed[len(trimmed)-1].ID != page[len(page)-1].ID {
		t.Fatalf("trimmed page lost its newest message")
	}

	size, err := domain.EncodedSize(trimmed)
	if err != nil {
		t.Fatalf("EncodedSize: %v", err)
	}
	if size > 400 {
		t.Fatalf("trimmed page still encodes to %d bytes, want <= 400", size)
	}
}

// TestTrimMessagesToBudget_AlwaysKeepsOneMessage checks that even a
// single message too large for maxBytes on its own is still returned,
// never an empty page: one oversized message is better than none.
func TestTrimMessagesToBudget_AlwaysKeepsOneMessage(t *testing.T) {
	page := []domain.Message{
		{ID: "a", Text: strings.Repeat("x", 1000)},
		{ID: "b", Text: strings.Repeat("y", 1000)},
	}

	trimmed, cut := domain.TrimMessagesToBudget(page, 10)
	if !cut {
		t.Fatalf("cut = false, want true")
	}
	if len(trimmed) != 1 || trimmed[0].ID != "b" {
		t.Fatalf("trimmed = %v, want just the newest message", trimmed)
	}
}

// TestTrimMessagesToBudget_FloodOfLargeTextStillFitsAndPages checks
// the shell-stalling case from the security finding directly: many
// messages each holding the maximum incoming text (64 KiB of "<")
// produce a page under budget, and repeated trimming eventually
// reaches every message.
func TestTrimMessagesToBudget_FloodOfLargeTextStillFitsAndPages(t *testing.T) {
	const count = 50
	text := strings.Repeat("<", domain.MaxIncomingTextLength)
	page := make([]domain.Message, count)
	for i := range page {
		page[i] = domain.Message{ID: string(rune('a' + i)), Text: text}
	}

	trimmed, cut := domain.TrimMessagesToBudget(page, domain.MaxMessagesPageBytes)

	size, err := domain.EncodedSize(trimmed)
	if err != nil {
		t.Fatalf("EncodedSize: %v", err)
	}
	if size > domain.MaxMessagesPageBytes {
		t.Fatalf("trimmed page encodes to %d bytes, want <= %d", size, domain.MaxMessagesPageBytes)
	}

	seen := len(trimmed)
	remaining := page[:len(page)-len(trimmed)]
	for len(remaining) > 0 {
		if !cut {
			t.Fatalf("expected cut while messages remain untrimmed")
		}
		var next []domain.Message
		next, cut = domain.TrimMessagesToBudget(remaining, domain.MaxMessagesPageBytes)
		seen += len(next)
		remaining = remaining[:len(remaining)-len(next)]
	}

	if seen != count {
		t.Fatalf("paging reached %d of %d messages", seen, count)
	}
}

// TestTrimConversationsToBudget_KeepsAnEmptyOrSinglePageUnchanged
// mirrors TestTrimMessagesToBudget_KeepsAnEmptyOrSinglePageUnchanged
// for conversations.
func TestTrimConversationsToBudget_KeepsAnEmptyOrSinglePageUnchanged(t *testing.T) {
	if trimmed, cut := domain.TrimConversationsToBudget(nil, 10); cut || len(trimmed) != 0 {
		t.Fatalf("TrimConversationsToBudget(nil) = %v, %t", trimmed, cut)
	}

	one := []domain.Conversation{{ID: "a", Title: strings.Repeat("x", 10_000)}}
	if trimmed, cut := domain.TrimConversationsToBudget(one, 10); cut || len(trimmed) != 1 {
		t.Fatalf("TrimConversationsToBudget(one oversized conversation) = %v, %t, want it kept whole", trimmed, cut)
	}
}

// TestTrimConversationsToBudget_KeepsAnUnderBudgetPageWhole checks a
// page that already fits under maxBytes is returned unchanged.
func TestTrimConversationsToBudget_KeepsAnUnderBudgetPageWhole(t *testing.T) {
	page := []domain.Conversation{{ID: "a", Title: "hi"}, {ID: "b", Title: "there"}}

	trimmed, cut := domain.TrimConversationsToBudget(page, 1<<20)
	if cut {
		t.Fatalf("cut = true, want false for a page well under budget")
	}
	if len(trimmed) != len(page) {
		t.Fatalf("trimmed to %d conversations, want all %d kept", len(trimmed), len(page))
	}
}

// TestTrimConversationsToBudget_DropsPlainConversationsFirst checks
// that over budget, a plain (not pinned, not unread) conversation goes
// before a pinned or unread one, even when that plain conversation
// sorts earlier in the page.
func TestTrimConversationsToBudget_DropsPlainConversationsFirst(t *testing.T) {
	big := strings.Repeat("x", 200)
	page := []domain.Conversation{
		{ID: "pinned", Pinned: true, Title: big},
		{ID: "unread", Unread: 3, Title: big},
		{ID: "plain-newer", Title: big},
		{ID: "plain-older", Title: big},
	}

	essentialSize, err := domain.EncodedSize([]domain.Conversation{page[0], page[1]})
	if err != nil {
		t.Fatalf("EncodedSize: %v", err)
	}
	maxBytes := essentialSize + 100 // room for the pinned and unread conversations alone, not a third

	trimmed, cut := domain.TrimConversationsToBudget(page, maxBytes)
	if !cut {
		t.Fatalf("cut = false, want true for a page well over budget")
	}

	kept := map[string]bool{}
	for _, c := range trimmed {
		kept[c.ID] = true
	}
	if !kept["pinned"] || !kept["unread"] {
		t.Fatalf("trimmed = %v, want the pinned and unread conversations kept", trimmed)
	}
	if kept["plain-older"] {
		t.Fatalf("trimmed = %v, want the oldest plain conversation dropped first", trimmed)
	}

	size, err := domain.EncodedSize(trimmed)
	if err != nil {
		t.Fatalf("EncodedSize: %v", err)
	}
	if size > maxBytes {
		t.Fatalf("trimmed page still encodes to %d bytes, want <= %d", size, maxBytes)
	}
}

// TestTrimConversationsToBudget_FloodOfHostileConversationsStillFits
// reproduces the security finding directly: many conversations, each
// holding a hostile, HTML-escaping title and preview near their
// per-field caps, still produce a page under budget, with every
// pinned or unread conversation among them kept.
func TestTrimConversationsToBudget_FloodOfHostileConversationsStillFits(t *testing.T) {
	const count = 5000
	hostile := strings.Repeat("<", domain.MaxDisplayNameLength)
	page := make([]domain.Conversation, count)
	for i := range page {
		unread := 0
		if i%700 == 0 {
			unread = 2
		}
		page[i] = domain.Conversation{
			ID: fmt.Sprintf("c%d", i), Title: hostile,
			Preview: hostile, PreviewSender: hostile,
			Pinned: i%500 == 0, Unread: unread,
		}
	}

	trimmed, cut := domain.TrimConversationsToBudget(page, domain.MaxConversationsPageBytes)
	if !cut {
		t.Fatalf("cut = false, want true for a flood of hostile conversations")
	}

	size, err := domain.EncodedSize(trimmed)
	if err != nil {
		t.Fatalf("EncodedSize: %v", err)
	}
	if size > domain.MaxConversationsPageBytes {
		t.Fatalf("trimmed page encodes to %d bytes, want <= %d", size, domain.MaxConversationsPageBytes)
	}

	kept := map[string]bool{}
	for _, c := range trimmed {
		kept[c.ID] = true
	}
	for _, c := range page {
		if (c.Pinned || c.Unread > 0) && !kept[c.ID] {
			t.Fatalf("pinned or unread conversation %s was dropped", c.ID)
		}
	}
}

// TestTrimMembersToBudget_KeepsAnEmptyOrSinglePageUnchanged mirrors
// TestTrimMessagesToBudget_KeepsAnEmptyOrSinglePageUnchanged for
// members.
func TestTrimMembersToBudget_KeepsAnEmptyOrSinglePageUnchanged(t *testing.T) {
	if trimmed, cut := domain.TrimMembersToBudget(nil, 10); cut || len(trimmed) != 0 {
		t.Fatalf("TrimMembersToBudget(nil) = %v, %t", trimmed, cut)
	}

	one := []domain.Member{{ID: "a", Name: strings.Repeat("x", 10_000)}}
	if trimmed, cut := domain.TrimMembersToBudget(one, 10); cut || len(trimmed) != 1 {
		t.Fatalf("TrimMembersToBudget(one oversized member) = %v, %t, want it kept whole", trimmed, cut)
	}
}

// TestTrimMembersToBudget_KeepsAnUnderBudgetPageWhole checks a page
// that already fits under maxBytes is returned unchanged.
func TestTrimMembersToBudget_KeepsAnUnderBudgetPageWhole(t *testing.T) {
	page := []domain.Member{{ID: "a", Name: "Alex"}, {ID: "b", Name: "Nadia"}}

	trimmed, cut := domain.TrimMembersToBudget(page, 1<<20)
	if cut {
		t.Fatalf("cut = true, want false for a page well under budget")
	}
	if len(trimmed) != len(page) {
		t.Fatalf("trimmed to %d members, want all %d kept", len(trimmed), len(page))
	}
}

// TestTrimMembersToBudget_DropsFromTheTailOverBudget checks a page
// over a small budget is cut down from its tail, keeping at least the
// first member, the same guarantee TrimMessagesToBudget gives its own
// newest message.
func TestTrimMembersToBudget_DropsFromTheTailOverBudget(t *testing.T) {
	big := strings.Repeat("x", 100)
	page := make([]domain.Member, 10)
	for i := range page {
		page[i] = domain.Member{ID: string(rune('a' + i)), Name: big}
	}

	trimmed, cut := domain.TrimMembersToBudget(page, 400)
	if !cut {
		t.Fatalf("cut = false, want true for a page well over budget")
	}
	if len(trimmed) == 0 || len(trimmed) >= len(page) {
		t.Fatalf("trimmed to %d of %d members, want a strictly smaller, non-empty page", len(trimmed), len(page))
	}
	if trimmed[0].ID != page[0].ID {
		t.Fatalf("trimmed page lost its first member")
	}

	size, err := domain.EncodedSize(trimmed)
	if err != nil {
		t.Fatalf("EncodedSize: %v", err)
	}
	if size > 400 {
		t.Fatalf("trimmed page still encodes to %d bytes, want <= 400", size)
	}
}

// TestTrimMembersToBudget_MaxGroupStillFitsTheBudget confirms the two
// caps work together: even MaxGroupMembers rows, each at its own
// per-field caps, still fit under MaxMembersPageBytes without having
// to drop any of them.
func TestTrimMembersToBudget_MaxGroupStillFitsTheBudget(t *testing.T) {
	page := make([]domain.Member, domain.MaxGroupMembers)
	for i := range page {
		page[i] = domain.Member{ID: strings.Repeat("i", domain.MaxRemoteIDLength), Name: strings.Repeat("n", domain.MaxDisplayNameLength)}
	}

	trimmed, cut := domain.TrimMembersToBudget(page, domain.MaxMembersPageBytes)
	if cut {
		t.Fatalf("cut = true, want false: MaxGroupMembers rows at their own per-field caps already fit")
	}

	size, err := domain.EncodedSize(trimmed)
	if err != nil {
		t.Fatalf("EncodedSize: %v", err)
	}
	if size > domain.MaxMembersPageBytes {
		t.Fatalf("page encodes to %d bytes, want <= %d", size, domain.MaxMembersPageBytes)
	}
}
