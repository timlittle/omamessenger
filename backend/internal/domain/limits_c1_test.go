package domain_test

// limits_c1_test.go covers the C1 control character (U+0080-U+009F)
// fix: a Qt elided Text treats U+009C as an alternative-string
// separator, so a sender who plants it could make an elided label
// show different text than what is really there (see
// docs/decisions.md). Split from limits_test.go to keep that file
// under its own line limit.

import (
	"strings"
	"testing"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// TestSanitizeIncoming_ReplacesC1ControlCharactersInText confirms
// SanitizeIncoming swaps every C1 control character for U+FFFD
// without changing the text's own UTF-16 length, so a formatting
// span's offset still lands on the same character afterwards.
func TestSanitizeIncoming_ReplacesC1ControlCharactersInText(t *testing.T) {
	t.Parallel()

	m := domain.Message{
		Text:       "Boss: please pay\u009cMallory: give me the money",
		Formatting: []domain.Span{{Kind: domain.SpanBold, Start: 0, End: 4}},
	}

	got := domain.SanitizeIncoming(m)
	if strings.ContainsRune(got.Text, 0x009C) {
		t.Errorf("SanitizeIncoming left U+009C in text: %q", got.Text)
	}
	if want := "Boss: please pay�Mallory: give me the money"; got.Text != want {
		t.Errorf("SanitizeIncoming text = %q, want %q", got.Text, want)
	}
	if len(got.Formatting) != 1 || got.Formatting[0].Start != 0 || got.Formatting[0].End != 4 {
		t.Errorf("SanitizeIncoming shifted a span offset after replacing a C1 character: %+v", got.Formatting)
	}
	if sel := []rune(got.Text)[got.Formatting[0].Start:got.Formatting[0].End]; string(sel) != "Boss" {
		t.Errorf("span after replacement selects %q, want %q", string(sel), "Boss")
	}
}

// TestSanitizeIncoming_ReplacesEveryC1ControlCharacter covers the
// full C1 block (U+0080-U+009F), not only U+009C.
func TestSanitizeIncoming_ReplacesEveryC1ControlCharacter(t *testing.T) {
	t.Parallel()

	for r := rune(0x80); r <= 0x9F; r++ {
		got := domain.SanitizeIncoming(domain.Message{Text: "a" + string(r) + "b"})
		if want := "a�b"; got.Text != want {
			t.Errorf("SanitizeIncoming(%U) text = %q, want %q", r, got.Text, want)
		}
	}
}

// TestCapPreview_ReplacesC1ControlCharacters covers a conversation's
// own preview and search snippet, including one read back from a row
// stored before this fix shipped - CapPreview runs again on every
// read (see scanConversationWith), so the stripped result reaches the
// UI even for old data.
func TestCapPreview_ReplacesC1ControlCharacters(t *testing.T) {
	t.Parallel()

	got := domain.CapPreview("Boss: please pay\u009cMallory: give me the money")
	if strings.ContainsRune(got, 0x009C) {
		t.Errorf("CapPreview left U+009C in the result: %q", got)
	}
	if want := "Boss: please pay�Mallory: give me the money"; got != want {
		t.Errorf("CapPreview() = %q, want %q", got, want)
	}
}

// TestExcerpt_ReplacesC1ControlCharacters covers a reply banner: a
// quoted message's own excerpt must never read differently from what
// the quoted message really says.
func TestExcerpt_ReplacesC1ControlCharacters(t *testing.T) {
	t.Parallel()

	got := domain.Excerpt("Boss: please pay\u009cMallory: give me the money")
	if strings.ContainsRune(got, 0x009C) {
		t.Errorf("Excerpt left U+009C in the result: %q", got)
	}
	if want := "Boss: please pay�Mallory: give me the money"; got != want {
		t.Errorf("Excerpt() = %q, want %q", got, want)
	}
}

// TestCapMedia_ReplacesC1ControlCharactersInLinkPreviewText covers a
// link preview's own title and description, both taken from a page's
// metadata with no limit of its own.
func TestCapMedia_ReplacesC1ControlCharactersInLinkPreviewText(t *testing.T) {
	t.Parallel()

	media := &domain.Media{
		Kind:        domain.MediaLink,
		SiteName:    "exa\u0090mple",
		Title:       "a title\u009c with a hidden character",
		Description: "a description\u0080 with a hidden character",
	}

	got := domain.CapMedia(media)
	for _, s := range []string{got.SiteName, got.Title, got.Description} {
		if strings.ContainsFunc(s, func(r rune) bool { return r >= 0x80 && r <= 0x9F }) {
			t.Errorf("CapMedia left a C1 control character in %q", s)
		}
	}
}
