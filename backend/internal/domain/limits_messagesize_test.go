package domain_test

// limits_messagesize_test.go covers CapMessageSize, the backstop that
// keeps one message's own encoded size under MaxMessageEventBytes
// even when every per-field cap on its own allows a message near all
// of them at once (see docs/decisions.md).

import (
	"math/rand"
	"strings"
	"testing"
	"unicode/utf8"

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

// maxPollOptions builds n poll options, each with its own id and text
// at their own per-field cap.
func maxPollOptions(n int) []domain.PollOption {
	options := make([]domain.PollOption, n)
	for i := range options {
		options[i] = domain.PollOption{
			ID: strings.Repeat("i", domain.MaxRemoteIDLength), Text: strings.Repeat("<", domain.MaxPollOptionTextLength),
		}
	}

	return options
}

// TestCapMessageSize_DropsPollOptionsWhenNothingElseIsEnough
// reproduces a poll whose own options, at their own per-field caps but
// in overwhelming number, carry too much overhead on their own: the
// poll's question and identity survive, only its options go.
func TestCapMessageSize_DropsPollOptionsWhenNothingElseIsEnough(t *testing.T) {
	t.Parallel()

	m := domain.Message{
		ID: "m1", Text: "hi",
		Media: &domain.Media{Kind: domain.MediaPoll, Poll: &domain.Poll{Question: "q", Options: maxPollOptions(3_000)}},
	}

	got := domain.CapMessageSize(m)

	if got.Media == nil || got.Media.Poll == nil {
		t.Fatal("poll was dropped entirely, want its question kept with only its options cleared")
	}
	if len(got.Media.Poll.Options) != 0 {
		t.Errorf("Poll kept %d options, want them dropped once their sheer number was the problem", len(got.Media.Poll.Options))
	}
	if got.Media.Poll.Question != "q" {
		t.Errorf("Poll.Question = %q, want it kept", got.Media.Poll.Question)
	}
	assertFitsBudget(t, got)
}

// TestCapMessageSize_DropsThePollWhenDroppingOptionsIsNotEnough
// reproduces a poll with no options at all, just an oversized
// question: dropping an already-empty options slice does nothing, so
// the poll itself is the next, and last, thing to go before text.
func TestCapMessageSize_DropsThePollWhenDroppingOptionsIsNotEnough(t *testing.T) {
	t.Parallel()

	m := domain.Message{
		ID: "m1", Text: "hi",
		Media: &domain.Media{Kind: domain.MediaPoll, Poll: &domain.Poll{Question: strings.Repeat("q", 600_000)}},
	}

	got := domain.CapMessageSize(m)

	if got.Media == nil {
		t.Fatal("Media was dropped entirely, want it kept with its poll cleared")
	}
	if got.Media.Poll != nil {
		t.Errorf("Poll = %+v, want it dropped once clearing its options was not enough", got.Media.Poll)
	}
	if got.Text != "hi" {
		t.Errorf("Text = %q, want it kept", got.Text)
	}
	assertFitsBudget(t, got)
}

// TestCapMessageSize_TruncatesTextAsALastResort reproduces a message
// whose text alone, even with every other field already at its own
// floor, is still too large to fit: the last lever is the text itself,
// cut on a UTF-16-safe boundary rather than left to blow the budget.
func TestCapMessageSize_TruncatesTextAsALastResort(t *testing.T) {
	t.Parallel()

	m := domain.Message{ID: "m1", Text: strings.Repeat("<", 2_000_000)}

	got := domain.CapMessageSize(m)

	if len(got.Text) >= len(m.Text) {
		t.Fatalf("Text was not shortened: %d bytes, want fewer than %d", len(got.Text), len(m.Text))
	}
	if !utf8.ValidString(got.Text) {
		t.Error("CapMessageSize split a multi-byte rune while truncating text")
	}
	assertFitsBudget(t, got)
}

// TestCapMessageSize_TelegramStylePollWithManyHugeOptionIDsFitsBudget
// reproduces the security finding end to end: Telegram's own connector
// turns a service's raw, unbounded option bytes into an id with
// base64 (see connector/telegram/poll.go's pollOptionID), so a
// hostile service handing out 64 options with huge option bytes must
// still end up well under budget once SanitizeIncoming - the one
// function app.Ingest calls for every incoming poll update - has run.
func TestCapMessageSize_TelegramStylePollWithManyHugeOptionIDsFitsBudget(t *testing.T) {
	t.Parallel()

	options := make([]domain.PollOption, 64)
	for i := range options {
		options[i] = domain.PollOption{ID: strings.Repeat("x", 10_000), Text: "option", Votes: 1}
	}
	m := domain.Message{
		ID: "m1", Text: "vote now",
		Media: &domain.Media{Kind: domain.MediaPoll, Poll: &domain.Poll{Question: "which one", Options: options}},
	}

	got := domain.SanitizeIncoming(m)

	for _, o := range got.Media.Poll.Options {
		if len(o.ID) > domain.MaxRemoteIDLength {
			t.Errorf("kept an option with a %d-byte id, want it dropped", len(o.ID))
		}
	}
	assertFitsBudget(t, got)
}

// maxMessage builds a message with every field at its own per-field
// cap at once, every piece of sender-controlled text filled with "<" -
// the character encoding/json escapes to six bytes - so the result is
// the worst case every per-field cap alone allows through.
func maxMessage() domain.Message {
	spans := make([]domain.Span, domain.MaxFormattingSpans)
	for i := range spans {
		spans[i] = domain.Span{Kind: domain.SpanLink, Start: 0, End: 1, URL: strings.Repeat("<", domain.MaxURLLength)}
	}

	mentions := make([]domain.Mention, domain.MaxMentions)
	for i := range mentions {
		mentions[i] = domain.Mention{Name: strings.Repeat("<", domain.MaxDisplayNameLength), UserID: strings.Repeat("<", domain.MaxRemoteIDLength), Offset: 0, Length: 1}
	}

	reactions := make([]domain.Reaction, domain.MaxReactions)
	for i := range reactions {
		reactions[i] = domain.Reaction{Emoji: strings.Repeat("<", domain.MaxReactionEmojiLength), Count: 1}
	}

	return domain.Message{
		ID: "m1", ConversationID: "c1", RemoteID: "r1", SenderID: "s1",
		SenderName: strings.Repeat("<", domain.MaxDisplayNameLength),
		Text:       strings.Repeat("<", domain.MaxIncomingTextLength),
		Formatting: spans, Mentions: mentions, Reactions: reactions,
		ReplyTo: &domain.Reply{
			RemoteID: strings.Repeat("<", domain.MaxRemoteIDLength), SenderID: strings.Repeat("<", domain.MaxRemoteIDLength),
			SenderName: strings.Repeat("<", domain.MaxDisplayNameLength), Text: strings.Repeat("<", domain.ExcerptLength),
		},
		Media: &domain.Media{
			Kind: domain.MediaLink,
			URL:  strings.Repeat("<", domain.MaxURLLength), FileName: strings.Repeat("<", domain.MaxFileNameLength),
			SiteName: strings.Repeat("<", domain.MaxLinkPreviewFieldLength), Title: strings.Repeat("<", domain.MaxLinkPreviewFieldLength),
			Description: strings.Repeat("<", domain.MaxLinkPreviewDescriptionLength), Thumb: strings.Repeat("<", domain.MaxInlineThumbLen),
			Poll: &domain.Poll{Question: strings.Repeat("<", domain.MaxPollQuestionLength), Options: maxPollOptions(domain.MaxPollOptions)},
		},
	}
}

// TestCapMessageSize_WorstCaseEveryFieldAtItsCapWithAngleBracketsFitsBudget
// combines every field at its own per-field cap, all filled with "<",
// the character that costs the most once JSON-escaped: the security
// review's own worst case. CapMessageSize must still bring it under
// MaxMessageEventBytes.
func TestCapMessageSize_WorstCaseEveryFieldAtItsCapWithAngleBracketsFitsBudget(t *testing.T) {
	t.Parallel()

	got := domain.CapMessageSize(maxMessage())
	assertFitsBudget(t, got)
}

// TestCapMessageSize_RandomCombinationsNeverExceedBudget is a
// property-style check over many random combinations of which fields
// are present and how large each one is, some well past its own
// per-field cap: whatever the mix, CapMessageSize's result must always
// encode at or under MaxMessageEventBytes.
func TestCapMessageSize_RandomCombinationsNeverExceedBudget(t *testing.T) {
	t.Parallel()

	rng := rand.New(rand.NewSource(1))
	for i := 0; i < 50; i++ {
		m := randomMessage(rng)
		got := domain.CapMessageSize(m)
		assertFitsBudget(t, got)
	}
}

// randomMessage builds a message with a random mix of fields, each
// randomly sized up to past its own per-field cap, so repeated calls
// exercise every combination CapMessageSize's drop order has to
// handle.
func randomMessage(rng *rand.Rand) domain.Message {
	randomText := func(max int) string {
		return strings.Repeat("<", rng.Intn(max+max/4+1))
	}

	m := domain.Message{ID: "m1", Text: randomText(domain.MaxIncomingTextLength)}

	if rng.Intn(2) == 0 {
		spans := make([]domain.Span, rng.Intn(domain.MaxFormattingSpans+20))
		for i := range spans {
			spans[i] = domain.Span{Kind: domain.SpanLink, Start: 0, End: 1, URL: randomText(domain.MaxURLLength)}
		}
		m.Formatting = spans
	}

	if rng.Intn(2) == 0 {
		mentions := make([]domain.Mention, rng.Intn(domain.MaxMentions+20))
		for i := range mentions {
			mentions[i] = domain.Mention{Name: randomText(domain.MaxDisplayNameLength), UserID: "u", Offset: 0, Length: 1}
		}
		m.Mentions = mentions
	}

	if rng.Intn(2) == 0 {
		m.Media = &domain.Media{
			Kind: domain.MediaLink, Thumb: randomText(domain.MaxInlineThumbLen), Description: randomText(domain.MaxLinkPreviewDescriptionLength),
			Title: randomText(domain.MaxLinkPreviewFieldLength), SiteName: randomText(domain.MaxLinkPreviewFieldLength),
		}
		if rng.Intn(2) == 0 {
			m.Media.Kind = domain.MediaPoll
			m.Media.Poll = &domain.Poll{Question: randomText(domain.MaxPollQuestionLength), Options: maxPollOptions(rng.Intn(domain.MaxPollOptions + 200))}
		}
	}

	return m
}

// assertFitsBudget fails the test unless m encodes at or under
// MaxMessageEventBytes.
func assertFitsBudget(t *testing.T, m domain.Message) {
	t.Helper()

	size, err := domain.EncodedSize(m)
	if err != nil {
		t.Fatalf("EncodedSize: %v", err)
	}
	if size > domain.MaxMessageEventBytes {
		t.Fatalf("CapMessageSize result encodes to %d bytes, want <= %d", size, domain.MaxMessageEventBytes)
	}
}
