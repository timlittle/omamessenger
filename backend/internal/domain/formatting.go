package domain

import (
	"strings"
	"unicode"
)

// LinkSchemes are the URL schemes a link - a formatting span, a link
// preview, or anything else a connector reports as clickable - may
// open. A sender fully controls the URL behind a link span and, on
// WhatsApp, a link preview's own URL (see AllowedLinkURL), so this is
// the one place every connector checks before ever reporting a URL the
// UI will open with no filter of its own.
var LinkSchemes = map[string]bool{"http": true, "https": true, "mailto": true, "tg": true}

// AllowedLinkURL reports whether url is safe to open: its scheme is one
// LinkSchemes allows, it has no hidden or unusual runes, and, for
// http(s), a real "scheme://authority" shape (see hasHTTPAuthority).
// ui/lib/Format.js's spanURL mirrors this rule (docs/decisions.md).
func AllowedLinkURL(url string) bool {
	scheme, rest, ok := strings.Cut(url, ":")
	if !ok {
		return false
	}

	scheme = strings.ToLower(scheme)
	if !LinkSchemes[scheme] {
		return false
	}

	if strings.ContainsFunc(url, hasHiddenOrUnusualRune) {
		return false
	}

	isHTTP := scheme == "http" || scheme == "https"

	return !isHTTP || hasHTTPAuthority(rest)
}

// hasHiddenOrUnusualRune reports whether r is a backslash, a Unicode
// space or control character, or one of isHiddenFormatRune's "format"
// characters: none of these ever belongs in a real link. A backslash
// matters because a browser's WHATWG URL parser ends an http(s)
// authority at one, the same as a forward slash.
func hasHiddenOrUnusualRune(r rune) bool {
	return r == '\\' || unicode.IsSpace(r) || unicode.IsControl(r) || isHiddenFormatRune(r) || isBlankGlyphRune(r)
}

// blankGlyphRunes draws as empty space in common fonts but is a
// letter, not Unicode whitespace: U+115F HANGUL CHOSEONG FILLER,
// U+1160 HANGUL JUNGSEONG FILLER, U+2800 BRAILLE PATTERN BLANK,
// U+3164 HANGUL FILLER, U+FFA0 HALFWIDTH HANGUL FILLER. None of these
// is an ordinary Hangul syllable or jamo, or a real braille pattern,
// so plain Korean or braille text is never flagged (mirrors
// ui/lib/Format.js's BLANK_GLYPH_CHARS, docs/decisions.md).
var blankGlyphRunes = map[rune]bool{
	0x115F: true,
	0x1160: true,
	0x2800: true,
	0x3164: true,
	0xFFA0: true,
}

// isBlankGlyphRune reports whether r is one of blankGlyphRunes.
func isBlankGlyphRune(r rune) bool {
	return blankGlyphRunes[r]
}

// hiddenFormatRuneRanges are the inclusive [low, high] Unicode "format"
// (category Cf) ranges a spoofed link could use to hide or split its
// destination: the soft hyphen, the Arabic letter mark, the Mongolian
// vowel separator, zero-width spaces and marks, bidi controls, word
// joiner, invisible operators, variation selectors (both the BMP
// block and its supplement), the byte-order mark, and the tag
// characters.
var hiddenFormatRuneRanges = [][2]rune{
	{0x00AD, 0x00AD},
	{0x061C, 0x061C},
	{0x180E, 0x180E},
	{0x200B, 0x200F},
	{0x202A, 0x202E},
	{0x2060, 0x2064},
	{0x2066, 0x2069},
	{0xFE00, 0xFE0F},
	{0xFEFF, 0xFEFF},
	{0xE0000, 0xE007F},
	{0xE0100, 0xE01EF},
}

// isHiddenFormatRune reports whether r falls in one of
// hiddenFormatRuneRanges.
func isHiddenFormatRune(r rune) bool {
	for _, rg := range hiddenFormatRuneRanges {
		if r >= rg[0] && r <= rg[1] {
			return true
		}
	}

	return false
}

// hasHTTPAuthority reports whether rest (url with its scheme and colon
// already cut off) starts with "//" followed by a character that is
// not "/", "?" or "#": the shape an allowed http(s) authority must
// take, rejecting forms like "http:evil.example" a browser would still
// resolve a host for.
func hasHTTPAuthority(rest string) bool {
	authority, ok := strings.CutPrefix(rest, "//")
	if !ok {
		return false
	}

	return authority != "" && authority[0] != '/' && authority[0] != '?' && authority[0] != '#'
}

// Span is one formatting range over a message's Text: a clickable link, or
// a run of bold, italic, underline, strike, code, pre or spoiler styling.
// Start and End are in UTF-16 code units, the same convention Mention's
// Offset and Length use, so the UI can place a span with no conversion.
// URL is set only when Kind is SpanLink.
type Span struct {
	Kind  string `json:"kind"`
	Start int    `json:"start"`
	End   int    `json:"end"`
	URL   string `json:"url,omitempty"`
}

// Span kinds a connector can report and the UI knows how to render.
const (
	SpanLink      = "link"
	SpanBold      = "bold"
	SpanItalic    = "italic"
	SpanUnderline = "underline"
	SpanStrike    = "strike"
	SpanCode      = "code"
	SpanPre       = "pre"
	SpanSpoiler   = "spoiler"
)
