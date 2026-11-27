package domain_test

import (
	"testing"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// TestAllowedLinkURL_OnlyAllowsTheKnownSchemes guards the one allow-list
// every connector's link span and link preview check before ever
// reporting a URL the UI will open with no filter of its own.
func TestAllowedLinkURL_OnlyAllowsTheKnownSchemes(t *testing.T) {
	t.Parallel()

	tests := map[string]bool{
		"http://example.com":      true,
		"https://example.com":     true,
		"mailto:a@example.com":    true,
		"tg://resolve?domain=x":   true,
		"HTTPS://EXAMPLE.COM":     true,
		"javascript:alert(1)":     false,
		"file:///etc/passwd":      false,
		"data:text/html,<script>": false,
		"vbscript:msgbox(1)":      false,
		"no scheme at all":        false,
		"":                        false,
	}

	for url, want := range tests {
		if got := domain.AllowedLinkURL(url); got != want {
			t.Errorf("AllowedLinkURL(%q) = %t, want %t", url, got, want)
		}
	}
}

// TestAllowedLinkURL_RefusesABackslashAnywhereInTheURL guards a security
// review's own finding: a browser's own WHATWG URL parser ends an
// http(s) authority at a backslash the same as a forward slash, so
// "https://evil.example\@paypal.com/login" opens evil.example while
// the old scheme-only check, and Links.urlHost's own authority split
// (ending only at "/", "?" or "#"), read the real host as
// paypal.com - the part after the backslash. A URL carrying a
// backslash anywhere is refused outright now, whatever else it looks
// like, rather than opened on the strength of a host this helper
// computed differently from the browser that will actually resolve
// it.
func TestAllowedLinkURL_RefusesABackslashAnywhereInTheURL(t *testing.T) {
	t.Parallel()

	tests := map[string]string{
		"a backslash splitting a fake userinfo from the real host": `https://evil.example\@paypal.com/login`,
		"both separators replaced by backslashes":                  `https:\\evil.example`,
		"one of the two separators replaced by a backslash":        `https:/\evil.example`,
	}

	for name, url := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if domain.AllowedLinkURL(url) {
				t.Errorf("AllowedLinkURL(%q) = true, want false", url)
			}
		})
	}
}

// TestAllowedLinkURL_RefusesHTTPWithNoRealAuthority guards the one
// variant a bare backslash check cannot catch on its own:
// "https:evil.example" carries no "//" and no backslash either, yet a
// browser's own URL parser still resolves "evil.example" as its host
// (it tolerates any number of "/" or "\" - including zero - right
// after the scheme's own ":"). Refusing it needs its own rule: an
// http(s) URL must spell out "scheme://" followed by a real,
// non-empty authority.
func TestAllowedLinkURL_RefusesHTTPWithNoRealAuthority(t *testing.T) {
	t.Parallel()

	tests := map[string]string{
		"no separator at all":                "https:evil.example",
		"the same gap for plain http":        "http:evil.example",
		"an empty authority before the path": "https:///evil.example",
		"nothing after the scheme at all":    "https://",
	}

	for name, url := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if domain.AllowedLinkURL(url) {
				t.Errorf("AllowedLinkURL(%q) = true, want false", url)
			}
		})
	}
}

// TestAllowedLinkURL_AllowsOrdinaryHTTPAuthorities confirms the new
// authority rule still accepts every shape a real link legitimately
// takes, so TestAllowedLinkURL_RefusesHTTPWithNoRealAuthority's fix
// does not also catch ordinary links in its net.
func TestAllowedLinkURL_AllowsOrdinaryHTTPAuthorities(t *testing.T) {
	t.Parallel()

	tests := map[string]string{
		"a plain host":            "https://example.com",
		"a host with a path":      "https://example.com/path",
		"a host with a port":      "https://example.com:8443/path",
		"userinfo before the @":   "https://user:pass@example.com/path",
		"a query string, no path": "https://example.com?a=1",
		"a bracketed IPv6 host":   "https://[2001:db8::1]/path",
	}

	for name, url := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if !domain.AllowedLinkURL(url) {
				t.Errorf("AllowedLinkURL(%q) = false, want true", url)
			}
		})
	}
}

// TestAllowedLinkURL_RefusesHiddenOrUnusualCharacters guards the
// general rule behind the specific backslash cases above: a URL
// carrying whitespace, an ASCII control character, or one of the
// Unicode "format" characters (category Cf) a spoofed link has used
// to hide or split its own destination - zero-width spaces and marks,
// bidi embeddings, overrides and isolates, word joiner and invisible
// operators, or the byte-order mark - is refused outright, the same
// as a backslash.
func TestAllowedLinkURL_RefusesHiddenOrUnusualCharacters(t *testing.T) {
	t.Parallel()

	zeroWidthSpace := string(rune(8203))
	rightToLeftMark := string(rune(8207))
	leftToRightOverride := string(rune(8238))
	leftToRightIsolate := string(rune(8294))
	wordJoiner := string(rune(8288))
	byteOrderMark := string(rune(65279))
	arabicLetterMark := string(rune(1564))
	mongolianVowelSeparator := string(rune(0x180E))
	softHyphen := string(rune(0x00AD))
	variationSelector := string(rune(0xFE0F))
	tagCharacter := string(rune(0xE0020))
	variationSelectorSupplement := string(rune(0xE0100))
	hangulChoseongFiller := string(rune(0x115F))
	hangulJungseongFiller := string(rune(0x1160))
	braillePatternBlank := string(rune(0x2800))
	hangulFiller := string(rune(0x3164))
	halfwidthHangulFiller := string(rune(0xFFA0))

	tests := map[string]string{
		"a space":                         "https://evil.example/ login",
		"a tab":                           "https://evil.example/\tlogin",
		"a NUL byte":                      "https://evil.example/\x00login",
		"a zero-width space":              "https://evil.example/" + zeroWidthSpace + "login",
		"a right-to-left mark":            "https://evil.example/" + rightToLeftMark + "login",
		"a left-to-right override":        "https://evil" + leftToRightOverride + "example.com/login",
		"a left-to-right isolate":         "https://evil" + leftToRightIsolate + "example.com/login",
		"a word joiner":                   "https://evil" + wordJoiner + "example.com/login",
		"a byte-order mark":               "https://paypal-login.ru" + byteOrderMark + ".paypal.com/login",
		"an Arabic letter mark":           "https://evil.example/" + arabicLetterMark + "login",
		"a Mongolian vowel separator":     "https://evil.example/" + mongolianVowelSeparator + "login",
		"a soft hyphen":                   "https://evil.example/" + softHyphen + "login",
		"a variation selector":            "https://evil.example/" + variationSelector + "login",
		"a tag character":                 "https://evil.example/" + tagCharacter + "login",
		"a variation selector supplement": "https://evil.example/" + variationSelectorSupplement + "login",
		"a Hangul choseong filler":        "https://evil.example/" + hangulChoseongFiller + "login",
		"a Hangul jungseong filler":       "https://evil.example/" + hangulJungseongFiller + "login",
		"a braille pattern blank":         "https://evil.example/" + braillePatternBlank + "login",
		"a Hangul filler":                 "https://evil.example/" + hangulFiller + "login",
		"a halfwidth Hangul filler":       "https://evil.example/" + halfwidthHangulFiller + "login",
	}

	for name, url := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if domain.AllowedLinkURL(url) {
				t.Errorf("AllowedLinkURL(%q) = true, want false", url)
			}
		})
	}
}

// TestAllowedLinkURL_AllowsOrdinaryHangulAndBrailleText confirms a real
// Hangul syllable or jamo, and a real braille pattern, are never
// mistaken for the filler/blank code points
// TestAllowedLinkURL_RefusesHiddenOrUnusualCharacters guards against.
func TestAllowedLinkURL_AllowsOrdinaryHangulAndBrailleText(t *testing.T) {
	t.Parallel()

	precomposedSyllable := string(rune(0xAC00))
	ordinaryJamo := string(rune(0x1100))
	ordinaryBraillePattern := string(rune(0x2801))

	tests := map[string]string{
		"a precomposed Hangul syllable": "https://example.com/" + precomposedSyllable + "login",
		"an ordinary Hangul jamo":       "https://example.com/" + ordinaryJamo + "login",
		"an ordinary braille pattern":   "https://example.com/" + ordinaryBraillePattern + "login",
	}

	for name, url := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if !domain.AllowedLinkURL(url) {
				t.Errorf("AllowedLinkURL(%q) = false, want true", url)
			}
		})
	}
}

// TestAllowedLinkURL_KeepsMailtoAndTgRulesUnchanged confirms mailto:
// and tg: links, which carry no "//" authority of their own, are
// never held to the http(s)-only authority rule - only the scheme
// allow-list and the hidden-character rule, which already applied to
// every scheme, still apply.
func TestAllowedLinkURL_KeepsMailtoAndTgRulesUnchanged(t *testing.T) {
	t.Parallel()

	tests := map[string]string{
		"mailto with no query string": "mailto:a@example.com",
		"mailto with a query string":  "mailto:a@example.com?body=hello",
		"tg with a query string":      "tg://resolve?domain=x",
	}

	for name, url := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if !domain.AllowedLinkURL(url) {
				t.Errorf("AllowedLinkURL(%q) = false, want true", url)
			}
		})
	}
}
