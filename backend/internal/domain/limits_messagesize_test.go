package domain_test

// limits_messagesize_test.go covers CapMessageSize, the backstop that
// keeps one message's own encoded size under MaxMessageEventBytes
// even when every per-field cap on its own allows a message near all
// of them at once (see docs/decisions.md).

import (
	"strings"
	"testing"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// bigMessage builds a message near every one of its own per-field
// caps at once: the exact shape the security finding described as a
// single message that can near a megabyte on its own.
func bigMessage() domain.Message {
	spans := make([]domain.Span, domain.MaxFormattingSpans)
	for i := range spans {
		spans[i] = domain.Span{Kind: domain.SpanLink, Start: 0, End: 1, URL: "https://example.com/" + strings.Repeat("x", domain.MaxURLLength-21)}
	}

	mentions := make([]domain.Mention, domain.MaxMentions)
	for i := range mentions {
		mentions[i] = domain.Mention{Name: strings.Repeat("n", domain.MaxDisplayNameLength), Offset: 0, Length: 1, UserID: "u"}
	}

	return domain.Message{
		ID: "m1", Text: strings.Repeat("x", domain.MaxIncomingTextLength),
		Formatting: spans, Mentions: mentions,
		Media: &domain.Media{
			Kind: domain.MediaLink, Thumb: strings.Repeat("t", domain.MaxInlineThumbLen),
			Description: strings.Repeat("d", domain.MaxLinkPreviewDescriptionLength),
		},
	}
}

// TestCapMessageSize_LeavesASmallMessageUntouched confirms a message
// already under budget is returned unchanged.
func TestCapMessageSize_LeavesASmallMessageUntouched(t *testing.T) {
	t.Parallel()

	m := domain.Message{ID: "m1", Text: "hello"}
	got := domain.CapMessageSize(m)
	if got.Text != "hello" {
		t.Errorf("CapMessageSize(small message) = %+v, want it unchanged", got)
	}
}

// TestCapMessageSize_DropsFromLeastToMostEssential reproduces the
// security finding directly: a message near every one of its own
// per-field caps at once must still encode under MaxMessageEventBytes,
// with its own text always kept.
func TestCapMessageSize_DropsFromLeastToMostEssential(t *testing.T) {
	t.Parallel()

	got := domain.CapMessageSize(bigMessage())

	size, err := domain.EncodedSize(got)
	if err != nil {
		t.Fatalf("EncodedSize: %v", err)
	}
	if size > domain.MaxMessageEventBytes {
		t.Fatalf("CapMessageSize result encodes to %d bytes, want <= %d", size, domain.MaxMessageEventBytes)
	}
	if len(got.Text) != domain.MaxIncomingTextLength {
		t.Errorf("Text was touched, want it kept exactly as given: got %d bytes", len(got.Text))
	}
}

// TestCapMessageSize_DropsSpanURLsBeforeTheSpansThemselves confirms
// the drop order: a message that already fits once its spans' own
// URLs are cleared keeps the spans, never losing the bold, italic or
// other formatting they still carry over the text.
func TestCapMessageSize_DropsSpanURLsBeforeTheSpansThemselves(t *testing.T) {
	t.Parallel()

	spans := make([]domain.Span, domain.MaxFormattingSpans)
	for i := range spans {
		spans[i] = domain.Span{Kind: domain.SpanLink, Start: 0, End: 1, URL: "https://example.com/" + strings.Repeat("x", domain.MaxURLLength-21)}
	}
	m := domain.Message{ID: "m1", Text: "hi", Formatting: spans}

	got := domain.CapMessageSize(m)

	if len(got.Formatting) != domain.MaxFormattingSpans {
		t.Fatalf("Formatting = %d spans, want all %d kept once their URLs are cleared", len(got.Formatting), domain.MaxFormattingSpans)
	}
	for i, s := range got.Formatting {
		if s.URL != "" {
			t.Fatalf("span %d still has a URL, want it cleared before the spans are dropped", i)
		}
	}

	size, err := domain.EncodedSize(got)
	if err != nil {
		t.Fatalf("EncodedSize: %v", err)
	}
	if size > domain.MaxMessageEventBytes {
		t.Fatalf("CapMessageSize result encodes to %d bytes, want <= %d", size, domain.MaxMessageEventBytes)
	}
}

// TestCapMessageSize_DropsSpansEntirelyWhenClearingURLsIsNotEnough
// reproduces the step clearing a span's own URL alone cannot reach: a
// flood of spans still carries too much overhead even with no URL at
// all, so the spans themselves must go.
func TestCapMessageSize_DropsSpansEntirelyWhenClearingURLsIsNotEnough(t *testing.T) {
	t.Parallel()

	spans := make([]domain.Span, 20_000)
	for i := range spans {
		spans[i] = domain.Span{Kind: domain.SpanLink, Start: 0, End: 1, URL: "https://x"}
	}
	m := domain.Message{ID: "m1", Text: "hi", Formatting: spans}

	got := domain.CapMessageSize(m)

	if len(got.Formatting) != 0 {
		t.Fatalf("Formatting = %d spans, want all dropped once clearing their URLs was not enough", len(got.Formatting))
	}
	size, err := domain.EncodedSize(got)
	if err != nil {
		t.Fatalf("EncodedSize: %v", err)
	}
	if size > domain.MaxMessageEventBytes {
		t.Fatalf("CapMessageSize result encodes to %d bytes, want <= %d", size, domain.MaxMessageEventBytes)
	}
}

// TestCapMessageSize_DropsTheThumbnailWhenDroppingFormattingIsNotEnough
// reproduces a message with no formatting or mentions at all, just an
// oversized inline thumbnail: once formatting has nothing left to
// give, the thumbnail is the next to go.
func TestCapMessageSize_DropsTheThumbnailWhenDroppingFormattingIsNotEnough(t *testing.T) {
	t.Parallel()

	m := domain.Message{ID: "m1", Text: "hi", Media: &domain.Media{Kind: domain.MediaLink, Thumb: strings.Repeat("t", 600_000)}}

	got := domain.CapMessageSize(m)

	if got.Media == nil {
		t.Fatal("Media was dropped entirely, want it kept with its thumbnail cleared")
	}
	if got.Media.Thumb != "" {
		t.Errorf("Thumb = %d bytes, want it cleared", len(got.Media.Thumb))
	}
	size, err := domain.EncodedSize(got)
	if err != nil {
		t.Fatalf("EncodedSize: %v", err)
	}
	if size > domain.MaxMessageEventBytes {
		t.Fatalf("CapMessageSize result encodes to %d bytes, want <= %d", size, domain.MaxMessageEventBytes)
	}
}

// TestCapMessageSize_DropsTheDescriptionWhenDroppingTheThumbnailIsNotEnough
// reproduces a message whose oversized part is its link preview's own
// description rather than its thumbnail: clearing an already-empty
// thumbnail does nothing, so the description is the next to go.
func TestCapMessageSize_DropsTheDescriptionWhenDroppingTheThumbnailIsNotEnough(t *testing.T) {
	t.Parallel()

	m := domain.Message{ID: "m1", Text: "hi", Media: &domain.Media{Kind: domain.MediaLink, Description: strings.Repeat("d", 600_000)}}

	got := domain.CapMessageSize(m)

	if got.Media == nil {
		t.Fatal("Media was dropped entirely, want it kept with its description cleared")
	}
	if got.Media.Description != "" {
		t.Errorf("Description = %d bytes, want it cleared", len(got.Media.Description))
	}
	size, err := domain.EncodedSize(got)
	if err != nil {
		t.Fatalf("EncodedSize: %v", err)
	}
	if size > domain.MaxMessageEventBytes {
		t.Fatalf("CapMessageSize result encodes to %d bytes, want <= %d", size, domain.MaxMessageEventBytes)
	}
}

// TestCapMessageSize_DropsMentionsAsALastResort reproduces the final
// fallback: a message whose oversized part is its mentions, with
// nothing else to drop first, still ends up under budget once they
// are cleared, and its own text is kept regardless.
func TestCapMessageSize_DropsMentionsAsALastResort(t *testing.T) {
	t.Parallel()

	m := domain.Message{ID: "m1", Text: "hi", Mentions: []domain.Mention{{Name: strings.Repeat("m", 600_000)}}}

	got := domain.CapMessageSize(m)

	if len(got.Mentions) != 0 {
		t.Fatalf("Mentions = %d entries, want them dropped as a last resort", len(got.Mentions))
	}
	if got.Text != "hi" {
		t.Errorf("Text = %q, want it kept", got.Text)
	}
	size, err := domain.EncodedSize(got)
	if err != nil {
		t.Fatalf("EncodedSize: %v", err)
	}
	if size > domain.MaxMessageEventBytes {
		t.Fatalf("CapMessageSize result encodes to %d bytes, want <= %d", size, domain.MaxMessageEventBytes)
	}
}

// TestCapMessageSize_KeepsAMediaOnlyMessageWhole confirms a message
// with no formatting or mentions at all - just text and a link
// preview's thumbnail and description, each already at its own
// per-field cap - never needs anything dropped: those caps alone can
// never push a message over MaxMessageEventBytes; only formatting
// spans can, each carrying a URL up to MaxURLLength.
func TestCapMessageSize_KeepsAMediaOnlyMessageWhole(t *testing.T) {
	t.Parallel()

	m := domain.Message{
		ID: "m1", Text: strings.Repeat("<", domain.MaxIncomingTextLength),
		Media: &domain.Media{
			Kind: domain.MediaLink, Thumb: strings.Repeat("t", domain.MaxInlineThumbLen),
			Description: strings.Repeat("d", domain.MaxLinkPreviewDescriptionLength),
		},
	}

	got := domain.CapMessageSize(m)

	if got.Media == nil || got.Media.Thumb == "" || got.Media.Description == "" {
		t.Errorf("CapMessageSize = %+v, want the thumbnail and description kept", got.Media)
	}
}

// TestSanitizeIncoming_AppliesTheMessageSizeCap confirms the size cap
// runs as part of SanitizeIncoming itself, so every path that calls it
// - a newly arrived message and an edit alike - gets it automatically.
func TestSanitizeIncoming_AppliesTheMessageSizeCap(t *testing.T) {
	t.Parallel()

	got := domain.SanitizeIncoming(bigMessage())

	size, err := domain.EncodedSize(got)
	if err != nil {
		t.Fatalf("EncodedSize: %v", err)
	}
	if size > domain.MaxMessageEventBytes {
		t.Fatalf("SanitizeIncoming result encodes to %d bytes, want <= %d", size, domain.MaxMessageEventBytes)
	}
}
