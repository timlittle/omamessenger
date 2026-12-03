package domain_test

import (
	"encoding/json"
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
