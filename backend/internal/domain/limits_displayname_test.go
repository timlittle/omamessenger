package domain_test

import (
	"testing"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// TestCapDisplayName_StripsControlCharacters confirms an ASCII control
// character, including a newline, never survives in a display name: a
// name could otherwise carry one to break a single-line layout or hide
// part of itself.
func TestCapDisplayName_StripsControlCharacters(t *testing.T) {
	t.Parallel()

	got := domain.CapDisplayName("Mum\n\t\x00\x7f Impersonator")
	if got != "Mum Impersonator" {
		t.Errorf("CapDisplayName(%q) = %q, want control characters stripped", "Mum\\n\\t\\x00\\x7f Impersonator", got)
	}
}

// rightToLeftOverride and zeroWidthSpace are built from their own rune
// values, rather than written as literal characters or \u escapes in
// this file's own source: the two bidi and invisible-format characters
// these tests exist to confirm get stripped, spelled out any other way
// in a Go string literal, so there is nothing here for a reader - or
// an editor - to mistake for ordinary text.
var (
	rightToLeftOverride         = string(rune(0x202E))
	zeroWidthSpace              = string(rune(0x200B))
	zeroWidthJoiner             = string(rune(0x200D))
	arabicLetterMark            = string(rune(0x061C))
	mongolianVowelSeparator     = string(rune(0x180E))
	softHyphen                  = string(rune(0x00AD))
	variationSelector           = string(rune(0xFE0F))
	tagCharacter                = string(rune(0xE0020))
	variationSelectorSupplement = string(rune(0xE0100))
)

// TestCapDisplayName_StripsBidiAndFormatCharacters confirms the
// Unicode bidi override and invisible-format characters a self-chosen
// name could use to reorder or hide part of itself are stripped: the
// right-to-left override classically used to disguise a file
// extension, and the zero-width space.
func TestCapDisplayName_StripsBidiAndFormatCharacters(t *testing.T) {
	t.Parallel()

	got := domain.CapDisplayName("Mum" + rightToLeftOverride + zeroWidthSpace + "evil")
	if got != "Mumevil" {
		t.Errorf("CapDisplayName(%q) = %q, want bidi and format characters stripped", "Mum<RLO><ZWSP>evil", got)
	}
}

// TestCapDisplayName_KeepsZeroWidthJoiner confirms the zero-width
// joiner survives CapDisplayName, even though it sits inside the
// stripped range this cap otherwise removes: a real emoji sequence,
// such as a family or a profession, is several code points joined by
// it, and stripping it would break the glyph apart.
func TestCapDisplayName_KeepsZeroWidthJoiner(t *testing.T) {
	t.Parallel()

	family := "a" + zeroWidthJoiner + "b" + zeroWidthJoiner + "c"
	if got := domain.CapDisplayName(family); got != family {
		t.Errorf("CapDisplayName(%q) = %q, want the zero-width joiner kept", family, got)
	}
}

// TestCapDisplayName_StripsArabicLetterMark confirms the Arabic letter
// mark, a bidi control outside the contiguous ranges this cap already
// strips, is removed like the other invisible-format characters.
func TestCapDisplayName_StripsArabicLetterMark(t *testing.T) {
	t.Parallel()

	got := domain.CapDisplayName("Mum" + arabicLetterMark + "evil")
	if got != "Mumevil" {
		t.Errorf("CapDisplayName(%q) = %q, want the Arabic letter mark stripped", "Mum<ALM>evil", got)
	}
}

// TestCapDisplayName_StripsAdditionalInvisibleCharacters confirms the
// Mongolian vowel separator and soft hyphen - both invisible in a
// rendered name - are stripped the same as the other bidi and format
// characters above.
func TestCapDisplayName_StripsAdditionalInvisibleCharacters(t *testing.T) {
	t.Parallel()

	for name, ch := range map[string]string{
		"Mongolian vowel separator": mongolianVowelSeparator,
		"soft hyphen":               softHyphen,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got := domain.CapDisplayName("Mum" + ch + "evil")
			if got != "Mumevil" {
				t.Errorf("CapDisplayName with %s = %q, want it stripped", name, got)
			}
		})
	}
}

// TestCapDisplayName_KeepsVariationSelectorsAndTagCharacters confirms
// a variation selector and a tag character survive a display name:
// both are legitimate parts of emoji (a heart's own U+FE0F, a
// subdivision flag's tag sequence), not a spoofing trick.
func TestCapDisplayName_KeepsVariationSelectorsAndTagCharacters(t *testing.T) {
	t.Parallel()

	for name, ch := range map[string]string{
		"variation selector":            variationSelector,
		"tag character":                 tagCharacter,
		"variation selector supplement": variationSelectorSupplement,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			name := "heart" + ch
			if got := domain.CapDisplayName(name); got != name {
				t.Errorf("CapDisplayName(%q) = %q, want it kept", name, got)
			}
		})
	}
}

// TestCapDisplayName_StripsC1ControlCharacters confirms the C1 control
// block (U+0080-U+009F), invisible on screen but not caught by the
// ASCII control check alone, is stripped too: U+009C in particular
// could otherwise make an elided label show different text than what
// is really there.
func TestCapDisplayName_StripsC1ControlCharacters(t *testing.T) {
	t.Parallel()

	c1 := string(rune(0x009C))
	got := domain.CapDisplayName("Mum" + c1 + "evil")
	if got != "Mumevil" {
		t.Errorf("CapDisplayName(%q) = %q, want the C1 control character stripped", "Mum<C1>evil", got)
	}
}

// TestCapDisplayName_StripsLineAndParagraphSeparators confirms
// U+2028 and U+2029, which break a single-line display the same way
// a literal newline would, are stripped.
func TestCapDisplayName_StripsLineAndParagraphSeparators(t *testing.T) {
	t.Parallel()

	for name, ch := range map[string]rune{"line separator": 0x2028, "paragraph separator": 0x2029} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got := domain.CapDisplayName("Mum" + string(ch) + "evil")
			if got != "Mumevil" {
				t.Errorf("CapDisplayName with %s = %q, want it stripped", name, got)
			}
		})
	}
}

// TestCapFileName_StripsBidiAndFormatCharacters confirms a file name
// shown in the UI gets the same bidi and control stripping a display
// name does: a right-to-left override could otherwise make a
// dangerous extension read as a safe one.
func TestCapFileName_StripsBidiAndFormatCharacters(t *testing.T) {
	t.Parallel()

	got := domain.CapFileName("invoice" + rightToLeftOverride + "gnp.exe")
	if got != "invoicegnp.exe" {
		t.Errorf("CapFileName(%q) = %q, want the right-to-left override stripped", "invoice<RLO>gnp.exe", got)
	}
}

// TestCapFileName_KeepsVariationSelectorsAndTagCharacters confirms a
// file name carrying an emoji built from a variation selector or a
// tag character, such as a flag someone named a photo after, keeps it.
func TestCapFileName_KeepsVariationSelectorsAndTagCharacters(t *testing.T) {
	t.Parallel()

	name := "flag" + tagCharacter + ".jpg"
	if got := domain.CapFileName(name); got != name {
		t.Errorf("CapFileName(%q) = %q, want it kept", name, got)
	}
}
