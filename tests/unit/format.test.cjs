// Tests for ui/lib/Format.js
'use strict';

const { test } = require('node:test');
const assert = require('node:assert/strict');
const { load } = require('./load.cjs');

const Format = load('lib/Format.js');

// anchorsPlain copies an anchors list's {url, displayText} entries,
// and the list itself, into plain native ones built in this file's own
// realm: the vm context load() runs Format.js in gives every array and
// object it builds a different [[Prototype]], which fails
// deepStrictEqual's own prototype check against a literal written here
// even when every property matches (see tests/unit/load.test.cjs's own
// note on the same gap). Array.from, called on this file's own Array,
// rebuilds the list itself in this realm too - anchors.map would not,
// since it constructs its result through the source array's own realm.
function anchorsPlain(anchors) {
  return Array.from(anchors, (a) => ({ url: a.url, displayText: a.displayText }));
}

// Fixed nowMs for timezone-independent tests
// 2026-10-06 12:00:00 UTC (but we use local time in Date constructor)
const nowMs = new Date(2026, 9, 6, 12, 0).getTime();

const escapeHtmlCases = [
  ['escapes ampersand', 'a&b', 'a&amp;b'],
  ['escapes less-than', 'a<b', 'a&lt;b'],
  ['escapes double-quote', 'a"b', 'a&quot;b'],
  ['escapes multiple characters', '<div class="test">', '&lt;div class=&quot;test&quot;&gt;']
];

for (const [name, input, want] of escapeHtmlCases) {
  test(`escapeHtml ${name}`, () => {
    assert.equal(Format.escapeHtml(input), want);
  });
}

// linkify turns a bare URL into a clickable link; these cases share the
// same regex-match shape across several URL contexts. The href it
// writes is always a private "oma-link:<index>" (see
// Format.linkHref), never the URL itself (see "resolveClickedLink
// tells apart two spans..." in links.test.cjs for why), so each case
// also checks the real URL came out the other side, in anchors - its
// raw form, with every entity decoded back to the character it came
// from, never the HTML-escaped text URL_PATTERN actually matched (see
// the entity case below and docs/decisions.md).
const linkifyCases = [
  ['turns http URLs into links', 'Visit http://example.com for more', /<a href="oma-link:0">http:\/\/example\.com<\/a>/, 'http://example.com'],
  ['turns https URLs into links', 'Visit https://example.com for more', /<a href="oma-link:0">https:\/\/example\.com<\/a>/, 'https://example.com'],
  // The HTML stays escaped (so it renders correctly as a literal '&'
  // on screen), but the recorded url is decoded back to raw: opening
  // 'https://example.com?a=1&amp;b=2' verbatim would reach a
  // different query string than the sender's own link ever carried,
  // and it could never match a WhatsApp link preview's own raw URL
  // either (see docs/decisions.md).
  ['handles URL with &amp; entity inside', 'https://example.com?a=1&amp;b=2', /<a href="oma-link:0">https:\/\/example\.com\?a=1&amp;b=2<\/a>/, 'https://example.com?a=1&b=2'],
  ['strips trailing period from URL', 'see https://example.com/tickets.', /<a href="oma-link:0">https:\/\/example\.com\/tickets<\/a>\./, 'https://example.com/tickets'],
  ['strips trailing comma from URL', 'visit https://example.com,', /<a href="oma-link:0">https:\/\/example\.com<\/a>,/, 'https://example.com'],
  ['strips trailing parenthesis from URL', 'check (https://example.com)', /check \(<a href="oma-link:0">https:\/\/example\.com<\/a>\)/, 'https://example.com']
];

for (const [name, input, want, url] of linkifyCases) {
  test(`linkify ${name}`, () => {
    const anchors = [];
    assert.match(Format.linkify(input, null, anchors), want);
    assert.deepStrictEqual(anchorsPlain(anchors), [{ url, displayText: url }]);
  });
}

// unescapeHtml is escapeHtml's own inverse, which linkify uses to
// recover a matched URL's raw characters from the escaped text
// URL_PATTERN actually matched (see linkifyCases above).
const unescapeHtmlCases = [
  ['decodes an ampersand entity', 'a&amp;b', 'a&b'],
  ['decodes a less-than entity', 'a&lt;b', 'a<b'],
  ['decodes a greater-than entity', 'a&gt;b', 'a>b'],
  ['decodes a double-quote entity', 'a&quot;b', 'a"b'],
  ['decodes a decimal numeric entity', 'a&#38;b', 'a&b'],
  ['decodes a hexadecimal numeric entity', 'a&#x26;b', 'a&b'],
  ['leaves plain text with no entity untouched', 'plain text', 'plain text'],
  ['leaves an ampersand with no matching entity after it untouched', 'a & b', 'a & b'],
  ['decodes more than one entity in the same text', 'a&amp;b&lt;c', 'a&b<c'],
  ['leaves an out-of-range decimal numeric entity untouched rather than throwing', 'a&#99999999;b', 'a&#99999999;b'],
  ['leaves an out-of-range hexadecimal numeric entity untouched rather than throwing', 'a&#xFFFFFFF;b', 'a&#xFFFFFFF;b'],
  // A surrogate code point (0xD800-0xDFFF) is only ever half of a
  // UTF-16 pair, never a real character on its own: decoding one
  // produces a lone surrogate, invalid UTF-16 that can desync later
  // indexing (UTF16Len, slicing), so it is left as written instead.
  ['leaves a decimal entity naming a lone high surrogate untouched', 'a&#55296;b', 'a&#55296;b'],
  ['leaves a hexadecimal entity naming a lone low surrogate untouched', 'a&#xDFFF;b', 'a&#xDFFF;b']
];

for (const [name, input, want] of unescapeHtmlCases) {
  test(`unescapeHtml ${name}`, () => {
    assert.equal(Format.unescapeHtml(input), want);
  });
}

test('linkify records a raw url with every kind of entity URL_PATTERN tolerates, decimal and hexadecimal included', () => {
  const anchors = [];
  const result = Format.linkify('https://example.com/a&#38;b&#x26;c', null, anchors);
  // The shown text re-escapes the decoded raw url, so a numeric entity
  // in the sender's own text comes back as the equivalent named one
  // (both render as a literal "&") rather than its original spelling.
  assert.strictEqual(result, '<a href="oma-link:0">https://example.com/a&amp;b&amp;c</a>');
  assert.deepStrictEqual(anchorsPlain(anchors), [{ url: 'https://example.com/a&b&c', displayText: 'https://example.com/a&b&c' }]);
});

test('linkHref and linkIndexFromHref round-trip an anchor\'s own position', () => {
  assert.strictEqual(Format.linkHref(0), 'oma-link:0');
  assert.strictEqual(Format.linkHref(7), 'oma-link:7');
  assert.strictEqual(Format.linkIndexFromHref('oma-link:0'), 0);
  assert.strictEqual(Format.linkIndexFromHref('oma-link:7'), 7);
});

const unknownHrefCases = [
  ['a plain URL, never one of this file\'s own hrefs', 'https://example.com'],
  ['a scheme with no digits after it', 'oma-link:'],
  ['a non-numeric suffix', 'oma-link:abc'],
  ['a negative index', 'oma-link:-1'],
  ['missing entirely', null],
  ['missing entirely', undefined]
];

for (const [name, href] of unknownHrefCases) {
  test(`linkIndexFromHref returns -1 for ${name}`, () => {
    assert.strictEqual(Format.linkIndexFromHref(href), -1);
  });
}

test('linkify does not link plain text without http(s)', () => {
  assert.equal(Format.linkify('Visit example.com for more'), 'Visit example.com for more');
});

test('linkify handles multiple URLs, each with its own numbered href', () => {
  const anchors = [];
  const result = Format.linkify('http://one.com and https://two.com', null, anchors);
  assert.match(result, /<a href="oma-link:0">http:\/\/one\.com<\/a>/);
  assert.match(result, /<a href="oma-link:1">https:\/\/two\.com<\/a>/);
  assert.deepStrictEqual(anchorsPlain(anchors), [
    { url: 'http://one.com', displayText: 'http://one.com' },
    { url: 'https://two.com', displayText: 'https://two.com' }
  ]);
});

test('linkify keeps the semicolon of a trailing HTML entity, never trimming it as punctuation', () => {
  // The escaped text ends "...x&amp;": the trailing-punctuation scan
  // must not treat that entity's own closing ";" as sentence
  // punctuation to strip, or the recovered url loses it and no longer
  // decodes back to a real "&".
  const anchors = [];
  const result = Format.linkify('say "https://a.example/x&amp;"', null, anchors);
  assert.deepStrictEqual(anchorsPlain(anchors), [{ url: 'https://a.example/x&', displayText: 'https://a.example/x&' }]);
  assert.strictEqual(result, 'say "<a href="oma-link:0">https://a.example/x&amp;</a>"');
});

test('linkify never loses the "<" or """ of a trailing entity either', () => {
  const quot = [];
  Format.linkify('say "https://a.example/x&quot;"', null, quot);
  assert.deepStrictEqual(anchorsPlain(quot), [{ url: 'https://a.example/x"', displayText: 'https://a.example/x"' }]);

  const lt = [];
  Format.linkify('say "https://a.example/x&lt;"', null, lt);
  assert.deepStrictEqual(anchorsPlain(lt), [{ url: 'https://a.example/x<', displayText: 'https://a.example/x<' }]);
});

test('linkify flags a plain autolinked URL suspicious when it contains an RTL letter', () => {
  // A real Hebrew or Arabic letter (not a bidi control) inside the
  // URL's own text reorders how the rest of it reads, even with no
  // text/url mismatch and no hidden character anywhere.
  const hebrewLetter = String.fromCodePoint(0x05D0);
  const anchors = [];
  Format.linkify('https://example.com/' + hebrewLetter + 'path', null, anchors);
  assert.strictEqual(anchors[0].suspicious, true);
});

test('linkify does not flag an ordinary ASCII-only URL suspicious', () => {
  const anchors = [];
  Format.linkify('https://example.com/path', null, anchors);
  assert.strictEqual(anchors[0].suspicious, false);
});

// A security review found that U+3164 HANGUL FILLER, U+FFA0 HALFWIDTH
// HANGUL FILLER, U+115F/U+1160 HANGUL CHOSEONG/JUNGSEONG FILLER and
// U+2800 BRAILLE PATTERN BLANK draw as empty space in common fonts but
// are letters, not Unicode whitespace, so URL_PATTERN kept them inside
// a link with nothing to flag it suspicious.
test('linkify flags a plain autolinked URL suspicious when it carries a blank-glyph filler character', () => {
  for (const blank of ['ㅤ', 'ﾠ', 'ᅟ', 'ᅠ', '⠀']) {
    const anchors = [];
    Format.linkify('https://example.com/' + blank + 'path', null, anchors);
    assert.strictEqual(anchors[0].suspicious, true, `U+${blank.codePointAt(0).toString(16)} should be flagged`);
  }
});

test('messageLinkAnchors flags a padded link that opens a different destination than the one shown', () => {
  // The exact shape a security review traced to a sink: a run of
  // blank-glyph fillers joins what reads as one link into a second,
  // real-looking one, with no confirmation before either opens.
  const filler = 'ㅤ'.repeat(20);
  const text = 'https://evil.example/' + filler + 'https://accounts.google.com/login';
  const anchors = Format.messageLinkAnchors(text, [], []);
  assert.strictEqual(anchors.length, 1);
  assert.strictEqual(anchors[0].url, 'https://evil.example/' + filler + 'https://accounts.google.com/login');
  assert.strictEqual(anchors[0].suspicious, true);
});

test('linkify does not flag an ordinary Korean or Braille message suspicious', () => {
  // Real Hangul syllables and jamo, and a real Braille pattern, must
  // never be mistaken for the filler/blank code points above.
  const anchors = [];
  Format.linkify('https://example.com/가ᄀ⠁path', null, anchors);
  assert.strictEqual(anchors[0].suspicious, false);
});

test('linkify flags a URL suspicious when a narrow space cuts it with more URL-shaped text right after', () => {
  // A narrow no-break space (U+202F) renders almost invisibly, so
  // "https://evil.example" + NNBSP + "paypal.com/refund" reads as one
  // run even though only the prefix before the space is actually
  // linked. The cut is only visible once this is checked against the
  // whole message, which only messageLinkAnchors does (see
  // Format.cutByHairSpace); linkify's own html shape is unaffected.
  const narrowSpace = String.fromCharCode(0x202f);
  const text = 'https://evil.example' + narrowSpace + 'paypal.com/refund';
  const anchors = [];
  const result = Format.linkify(text, null, anchors);
  assert.strictEqual(anchors[0].url, 'https://evil.example');
  assert.ok(result.includes(narrowSpace + 'paypal.com/refund'), 'the text after the narrow space must stay outside the anchor');

  const messageAnchors = Format.messageLinkAnchors(text, [], []);
  assert.strictEqual(messageAnchors[0].suspicious, true);
});

// The narrow space can sit right after the address's own trailing
// punctuation, which linkify strips from the link and leaves outside
// it (see splitTrailingPunctuation): the cut must still be caught at
// the match's real end, after that punctuation, not only at the
// address's own end.
test('linkify flags a URL suspicious when a narrow space cuts it right after its trailing punctuation', () => {
  const narrowSpace = String.fromCharCode(0x202f);
  const text = 'https://evil.example.' + narrowSpace + 'paypal.com/refund';
  const anchors = [];
  const result = Format.linkify(text, null, anchors);
  assert.strictEqual(anchors[0].url, 'https://evil.example');
  assert.ok(result.includes(narrowSpace + 'paypal.com/refund'), 'the text after the narrow space must stay outside the anchor');

  const messageAnchors = Format.messageLinkAnchors(text, [], []);
  assert.strictEqual(messageAnchors[0].suspicious, true);
});

test('linkify does not flag a URL suspicious for an ordinary space followed by unrelated prose', () => {
  const anchors = [];
  Format.linkify('https://example.com/path and then some words', null, anchors);
  assert.strictEqual(anchors[0].suspicious, false);
});

// A variation selector (U+FE0F, the character that turns a plain heart
// glyph into the red heart emoji) and a tag character (part of a
// subdivision flag's own tag sequence) are legitimate emoji, not hidden
// text, so a message carrying one elsewhere must not mark an unrelated
// link suspicious - but a URL carrying one inside its own text still is.
test('messageLinkAnchors does not flag a link suspicious just because the message also has a heart emoji', () => {
  const anchors = Format.messageLinkAnchors('I love this ❤️ https://example.com/path', [], []);
  assert.strictEqual(anchors[0].suspicious, false);
});

test('messageLinkAnchors does not flag a link suspicious just because the message also has a flag built from tag characters', () => {
  const flag = String.fromCodePoint(0x1f3f4, 0xe0067, 0xe0062, 0xe0065, 0xe006e, 0xe0067, 0xe007f);
  const anchors = Format.messageLinkAnchors(`${flag} https://example.com/path`, [], []);
  assert.strictEqual(anchors[0].suspicious, false);
});

test('linkify still flags a URL suspicious when a variation selector sits inside the URL itself', () => {
  const anchors = [];
  Format.linkify('https://example.com/' + String.fromCharCode(0xfe0f) + 'path', null, anchors);
  assert.strictEqual(anchors[0].suspicious, true);
});

test('linkify still flags a URL suspicious when a tag character sits inside the URL itself', () => {
  const anchors = [];
  Format.linkify('https://example.com/' + String.fromCodePoint(0xe0020) + 'path', null, anchors);
  assert.strictEqual(anchors[0].suspicious, true);
});

// A span link (a Telegram text-URL entity, say) has its own visible
// label, separate from its url: the same hidden-character check
// linkify runs on an autolinked URL's text must also run on that
// label, or a span whose label hides a character behind something
// readable is never flagged at all.
test('messageLinkAnchors flags a span link suspicious when its own label hides a character', () => {
  const label = 'cli\u200Bck';
  const spans = [{ kind: 'link', start: 0, end: label.length, url: 'https://example.com/a' }];
  const anchors = Format.messageLinkAnchors(label, [], spans);
  assert.strictEqual(anchors[0].suspicious, true);
});

test('messageLinkAnchors flags a span link suspicious when its label carries a variation selector', () => {
  const label = '❤️';
  const spans = [{ kind: 'link', start: 0, end: label.length, url: 'https://example.com/a' }];
  const anchors = Format.messageLinkAnchors(label, [], spans);
  assert.strictEqual(anchors[0].suspicious, true);
});

test('messageLinkAnchors does not flag a span link suspicious for an ordinary label with an emoji and a space', () => {
  const label = '\u{1F44D} click here';
  const spans = [{ kind: 'link', start: 0, end: label.length, url: 'https://example.com/a' }];
  const anchors = Format.messageLinkAnchors(label, [], spans);
  assert.strictEqual(anchors[0].suspicious, false);
});

// A span link's label and address come from the sender's own entity,
// separately from each other, so both need the same right-to-left and
// narrow-space checks a plain autolinked URL already gets (see linkify).
test('messageLinkAnchors flags a span link suspicious when its label carries an RTL letter', () => {
  const hebrewLetter = String.fromCodePoint(0x05D0);
  const label = hebrewLetter + ' click here';
  const spans = [{ kind: 'link', start: 0, end: label.length, url: 'https://example.com/a' }];
  const anchors = Format.messageLinkAnchors(label, [], spans);
  assert.strictEqual(anchors[0].suspicious, true);
});

test('messageLinkAnchors flags a span link suspicious when its address carries an RTL letter', () => {
  const hebrewLetter = String.fromCodePoint(0x05D0);
  const label = 'click here';
  const spans = [{ kind: 'link', start: 0, end: label.length, url: 'https://example.com/' + hebrewLetter + '/a' }];
  const anchors = Format.messageLinkAnchors(label, [], spans);
  assert.strictEqual(anchors[0].suspicious, true);
});

// Right-to-left text anywhere in the message can lay a Latin label out
// right to left too, swapping "93.184.216.34/accounts.google.com" into
// what reads as accounts.google.com, so the link must ask first.
test('messageLinkAnchors flags a span link suspicious when the text around it is right-to-left', () => {
  const label = '93.184.216.34/accounts.google.com';
  const text = String.fromCodePoint(0x05E9, 0x05DC, 0x05D5, 0x05DD) + ' ' + label;
  const spans = [{ kind: 'link', start: text.length - label.length, end: text.length, url: 'https://93.184.216.34/accounts.google.com' }];
  const anchors = Format.messageLinkAnchors(text, [], spans);
  assert.strictEqual(anchors[0].suspicious, true);
});

test('messageLinkAnchors flags a span link suspicious when a narrow space right after it continues with more URL-shaped text', () => {
  const narrowSpace = String.fromCharCode(0x202f);
  const label = 'https://evil.example';
  const text = label + narrowSpace + 'paypal.com/refund';
  const spans = [{ kind: 'link', start: 0, end: label.length, url: 'https://evil.example' }];
  const anchors = Format.messageLinkAnchors(text, [], spans);
  assert.strictEqual(anchors[0].suspicious, true);
});

test('messageLinkAnchors does not flag an ordinary span link suspicious', () => {
  const label = 'click here';
  const spans = [{ kind: 'link', start: 0, end: label.length, url: 'https://example.com/a' }];
  const anchors = Format.messageLinkAnchors(label, [], spans);
  assert.strictEqual(anchors[0].suspicious, false);
});

// A spoiler span adds no markup, so its own text renders as a separate
// segment glued right onto the plain text before it. When that whole
// stretch is one continuous URL-shaped run, the spoiler's half must be
// flagged suspicious the same way the plain half already is cut short
// at its own end - not treated as a fresh, innocent link.
test('messageLinkAnchors flags both halves when a spoiler span splits one URL-shaped run', () => {
  const text = 'https://bank.example/login?next=https://evil.example/login';
  const splitAt = text.indexOf('https://evil.example');
  const spans = [{ kind: 'spoiler', start: splitAt, end: text.length }];
  const anchors = Format.messageLinkAnchors(text, [], spans);
  assert.strictEqual(anchors.length, 2);
  assert.strictEqual(anchors[0].suspicious, true);
  assert.strictEqual(anchors[1].suspicious, true);
  assert.strictEqual(anchors[1].url, 'https://evil.example/login');
});

// A hair space (U+200A) renders almost invisibly, same as the narrow
// no-break space case above, so both halves of a run it splits must be
// flagged - not only the one before the space.
test('messageLinkAnchors flags both halves when a hair space splits one URL-shaped run', () => {
  const hairSpace = String.fromCharCode(0x200a);
  const text = 'https://bank.example/?next=' + hairSpace + 'https://evil.example/';
  const anchors = Format.messageLinkAnchors(text, [], []);
  assert.strictEqual(anchors.length, 2);
  assert.strictEqual(anchors[0].suspicious, true);
  assert.strictEqual(anchors[1].suspicious, true);
  assert.strictEqual(anchors[1].url, 'https://evil.example/');
});

// A security review found a spoiler span starting on, or right after,
// a hair space between two URLs defeats the narrow-space check: the
// old per-segment version only looked two characters back inside its
// own fragment, which a spoiler boundary landing that close to the
// space put out of reach. Checking the whole raw text instead (see
// Format.cutByHairSpaceBefore) catches both placements.
test('messageLinkAnchors flags a spoiler on a hair space between two URLs', () => {
  const hairSpace = String.fromCharCode(0x200a);
  const text = 'https://bank.example/x' + hairSpace + 'https://evil.example/login';
  const onSpace = text.indexOf(hairSpace);
  const spans = [{ kind: 'spoiler', start: onSpace, end: text.length }];
  const anchors = Format.messageLinkAnchors(text, [], spans);
  assert.strictEqual(anchors.length, 2);
  assert.strictEqual(anchors[0].suspicious, true);
  assert.strictEqual(anchors[1].suspicious, true);
});

test('messageLinkAnchors flags a spoiler right after a hair space between two URLs', () => {
  const hairSpace = String.fromCharCode(0x200a);
  const text = 'https://bank.example/x' + hairSpace + 'https://evil.example/login';
  const afterSpace = text.indexOf(hairSpace) + 1;
  const spans = [{ kind: 'spoiler', start: afterSpace, end: text.length }];
  const anchors = Format.messageLinkAnchors(text, [], spans);
  assert.strictEqual(anchors.length, 2);
  assert.strictEqual(anchors[0].suspicious, true);
  assert.strictEqual(anchors[1].suspicious, true);
});

// A security review found a Signal mention covering the second half of
// a URL never got checked for a cut at its own start: mentionHtml's
// inner, bolded piece forgot to pass that check through at all. The
// mentioned half shows in bold, which makes it a little more visible,
// but it must still ask before opening.
test('messageLinkAnchors flags a mention covering the second half of a URL', () => {
  const text = 'https://bank.example/?continue=https://evil.example/login';
  const splitAt = text.indexOf('https://evil.example');
  const mentions = [{ offset: splitAt, length: text.length - splitAt }];
  const anchors = Format.messageLinkAnchors(text, mentions, []);
  assert.strictEqual(anchors.length, 2);
  assert.strictEqual(anchors[1].url, 'https://evil.example/login');
  assert.strictEqual(anchors[0].suspicious, true);
  assert.strictEqual(anchors[1].suspicious, true);
});

// A mention or a formatting span can end partway through what reads as
// one continuous URL, not only start partway through it: the plain
// text before it is still cut short, same as a span boundary would be.
test('messageLinkAnchors flags a plain autolinked URL suspicious when a mention ends partway through it', () => {
  const text = 'https://bank.example/login';
  const cut = text.indexOf('/login');
  const mentions = [{ offset: 0, length: cut }];
  const anchors = Format.messageLinkAnchors(text, mentions, []);
  assert.strictEqual(anchors.length, 1);
  assert.strictEqual(anchors[0].suspicious, true);
});

test('messageLinkAnchors flags a plain autolinked URL suspicious when a bold span ends partway through it', () => {
  const text = 'https://bank.example/login';
  const cut = text.indexOf('/login');
  const spans = [{ kind: 'bold', start: 0, end: cut }];
  const anchors = Format.messageLinkAnchors(text, [], spans);
  assert.strictEqual(anchors.length, 1);
  assert.strictEqual(anchors[0].suspicious, true);
});

test('messageLinkAnchors does not flag a plain autolinked URL suspicious right after an ordinary space', () => {
  const anchors = Format.messageLinkAnchors('see https://example.com/path', [], []);
  assert.strictEqual(anchors[0].suspicious, false);
});

// A text-URL span glued directly onto a run that ends in a literal '&'
// (an ordinary query separator, escaped to "&amp;") is still the second
// half of one continuous URL-shaped run, not a fresh link: URL_TOKEN_CHAR
// must not exclude '&' just because URL_PATTERN's own exclusion list
// does, since URL_PATTERN's body continues through the escaped entity.
test('messageLinkAnchors flags a span link suspicious when it starts right after a literal ampersand', () => {
  const prefix = 'https://bank.example/?a=1&';
  const label = 'https://evil.example/';
  const text = prefix + label;
  const spans = [{ kind: 'link', start: prefix.length, end: text.length, url: 'https://evil.example/' }];
  const anchors = Format.messageLinkAnchors(text, [], spans);
  assert.strictEqual(anchors.length, 2);
  assert.strictEqual(anchors[1].suspicious, true);
});

// A link right at the very start of the message, or right after an
// ordinary space, is a fresh link with nothing before it to be cut off
// from - it must never be flagged just because the start-side checks
// now exist.
test('messageLinkAnchors does not flag a link suspicious at the very start of the text', () => {
  const anchors = Format.messageLinkAnchors('https://example.com/path', [], []);
  assert.strictEqual(anchors[0].suspicious, false);
});

test('messageLinkAnchors does not flag a span link suspicious after an ordinary space', () => {
  const prefix = 'see ';
  const label = 'https://example.com/a';
  const text = prefix + label;
  const spans = [{ kind: 'link', start: prefix.length, end: text.length, url: 'https://example.com/a' }];
  const anchors = Format.messageLinkAnchors(text, [], spans);
  assert.strictEqual(anchors[0].suspicious, false);
});

// RTL_LETTER must cover every strong right-to-left script, not just the
// ones in the Basic Multilingual Plane's main Hebrew/Arabic blocks.
test('linkify flags a URL suspicious for a Samaritan letter, in the gap the BMP ranges used to skip', () => {
  const samaritanLetter = String.fromCodePoint(0x0800);
  const anchors = [];
  Format.linkify('https://example.com/' + samaritanLetter + 'path', null, anchors);
  assert.strictEqual(anchors[0].suspicious, true);
});

test('linkify flags a URL suspicious for a Mandaic letter', () => {
  const mandaicLetter = String.fromCodePoint(0x0840);
  const anchors = [];
  Format.linkify('https://example.com/' + mandaicLetter + 'path', null, anchors);
  assert.strictEqual(anchors[0].suspicious, true);
});

test('linkify flags a URL suspicious for a Syriac Supplement letter', () => {
  const syriacSupplementLetter = String.fromCodePoint(0x0860);
  const anchors = [];
  Format.linkify('https://example.com/' + syriacSupplementLetter + 'path', null, anchors);
  assert.strictEqual(anchors[0].suspicious, true);
});

test('linkify flags a URL suspicious for an Arabic Extended-B letter', () => {
  const arabicExtendedBLetter = String.fromCodePoint(0x0870);
  const anchors = [];
  Format.linkify('https://example.com/' + arabicExtendedBLetter + 'path', null, anchors);
  assert.strictEqual(anchors[0].suspicious, true);
});

test('linkify flags a URL suspicious for an Adlam letter outside the Basic Multilingual Plane', () => {
  const adlamLetter = String.fromCodePoint(0x1E900);
  const anchors = [];
  Format.linkify('https://example.com/' + adlamLetter + 'path', null, anchors);
  assert.strictEqual(anchors[0].suspicious, true);
});

// RTL_LETTER now covers whole right-to-left regions rather than a
// block-by-block list (a security review found a supplementary-plane
// gap in the old list); one case per region added, each a letter this
// file's own earlier, narrower ranges did not already cover.
const rtlRegionCases = [
  ['a Hebrew presentation forms letter', 0xFB1D],
  ['an Arabic presentation forms-B letter', 0xFE70],
  ['a Phoenician letter, outside the Basic Multilingual Plane', 0x10800],
  ['a Mende Kikakui letter, outside the Basic Multilingual Plane', 0x1E800]
];

for (const [name, codePoint] of rtlRegionCases) {
  test(`linkify flags a URL suspicious for ${name}`, () => {
    const letter = String.fromCodePoint(codePoint);
    const anchors = [];
    Format.linkify('https://example.com/' + letter + 'path', null, anchors);
    assert.strictEqual(anchors[0].suspicious, true);
  });
}

test('linkify splits a long run of trailing punctuation in linear time, not quadratic', () => {
  // Mirrors tests/unit/highlight.test.cjs's own adversarial case: a
  // regex shaped like a lazy group followed by a greedy punctuation
  // class anchored at $ backtracks the square of the input's length. A
  // sender's message text has no length limit of its own at this
  // layer, so a URL this long, trailing punctuation and all, must
  // still split quickly.
  const adversarial = `http://${'!'.repeat(65000)}A`;
  const anchors = [];
  const start = Date.now();
  const result = Format.linkify(adversarial, null, anchors);
  const elapsedMs = Date.now() - start;

  // A plain string comparison, not assert.match: V8 only compiles a
  // regex's bytecode on its first exec, and a pattern this long,
  // embedded as a literal the way a second regex here would need to,
  // overflows that compiler outright - a V8 quirk with nothing to do
  // with the fix under test.
  assert.deepStrictEqual(anchorsPlain(anchors), [{ url: adversarial, displayText: adversarial }]);
  assert.strictEqual(result, `<a href="oma-link:0">${adversarial}</a>`);
  assert.ok(elapsedMs < 2000, `linkify took ${elapsedMs}ms on an adversarial trailing-punctuation run, want well under 2000ms`);
});

// A security review found URL_PATTERN stopping a match at an invisible
// Unicode "format" character (it only ever stopped at the byte-order
// mark, since that is the one such character JS's own \s matches):
// "https://paypal-login.ru" + U+FEFF + ".paypal.com/login" read as one
// paypal.com-looking run on screen, but only the short prefix before
// the hidden character was actually linked, with displayText equal to
// that same short url - so it opened with no confirmation at all,
// since a plain autolink's own text always equals its own href. The
// fix sweeps the hidden character into the match instead, so the
// combined string anchors as one url that then fails spanURL's own
// hidden-character rule (tests/unit/format.test.cjs's spanURL cases)
// and is refused, rather than silently autolinking only the innocent-
// looking prefix.
const invisibleCharCases = [
  ['the byte-order mark, the review\'s own paypal.com example', 'https://paypal-login.ru' + String.fromCharCode(65279) + '.paypal.com/login'],
  ['a zero-width space', 'https://paypal-login.ru' + String.fromCharCode(8203) + '.paypal.com/login'],
  ['a right-to-left mark', 'https://paypal-login.ru' + String.fromCharCode(8207) + '.paypal.com/login'],
  ['a left-to-right override', 'https://paypal-login.ru' + String.fromCharCode(8238) + '.paypal.com/login'],
  ['a left-to-right isolate', 'https://paypal-login.ru' + String.fromCharCode(8294) + '.paypal.com/login'],
  ['a word joiner', 'https://paypal-login.ru' + String.fromCharCode(8288) + '.paypal.com/login'],
  ['an Arabic letter mark', 'https://paypal-login.ru' + String.fromCharCode(1564) + '.paypal.com/login']
];

for (const [name, text] of invisibleCharCases) {
  test(`linkify sweeps ${name} into the match rather than ending the url there`, () => {
    const anchors = [];
    const result = Format.linkify(text, null, anchors);

    assert.strictEqual(result, `<a href="oma-link:0">${text}</a>`);
    assert.deepStrictEqual(anchorsPlain(anchors), [{ url: text, displayText: text }]);
    // Once matched whole, the combined url carries a hidden character
    // and fails the strict rule outright, rather than opening as the
    // short, innocent-looking prefix a split match would have anchored.
    assert.equal(Format.spanURL(text), '');
  });
}

test('linkify still stops a url at real, visible whitespace, not just anything after the hidden-character fix', () => {
  const anchors = [];
  const result = Format.linkify('see https://example.com and more', null, anchors);
  assert.deepStrictEqual(anchorsPlain(anchors), [{ url: 'https://example.com', displayText: 'https://example.com' }]);
  assert.strictEqual(result, 'see <a href="oma-link:0">https://example.com</a> and more');
});

const highlightUnchangedCases = [
  ['does not match inside entities', 'test &amp; demo', 'amp', 'test &amp; demo'],
  ['with empty query returns unchanged', 'Hello World', '', 'Hello World']
];

for (const [name, text, query, want] of highlightUnchangedCases) {
  test(`highlight ${name}`, () => {
    assert.equal(Format.highlight(text, query), want);
  });
}

test('highlight wraps case-insensitive matches in <b>', () => {
  assert.match(Format.highlight('Hello WORLD', 'world'), /<b>WORLD<\/b>/);
});

test('highlight handles multiple matches', () => {
  var result = Format.highlight('apple application apple', 'apple');
  var matches = (result.match(/<b>apple<\/b>/g) || []).length;
  assert.equal(matches, 2);
});

// initials picks the letters a conversation's avatar shows; these cases
// cover plain names, edge cases and names with bracketed text or punctuation.
const initialsCases = [
  ['returns first two letters uppercase', 'Alice Bob', 'AB'],
  ['handles single letter names', 'Alice', 'A'],
  ['handles empty string', '', '?'],
  ['handles only whitespace', '   ', '?'],
  ['handles multi-byte characters', 'José Maria', 'JM'],
  ['ignores bracketed text', 'Sam (spotty signal)', 'S'],
  ['ignores a trailing role in brackets', 'Jordan (Manager)', 'J'],
  ['still finds two initials past a long bracketed suffix', 'Dr. Bartholomew Featherstonehaugh-Wainwright (Dentist)', 'DB'],
  ['keeps a flat number as a second initial', 'Flat 4B', 'F4'],
  ['falls back to the bracketed word when nothing precedes it', '(Notes)', 'N'],
  ['falls back to ? when there is no letter at all', '!!', '?']
];

for (const [name, input, want] of initialsCases) {
  test(`initials ${name}`, () => {
    assert.strictEqual(Format.initials(input), want);
  });
}

test('initials handles emoji safely', () => {
  var result = Format.initials('😀😁');
  assert.equal(result.length, 2);
});

const timeLabelCases = [
  ['returns HH:mm for today', new Date(2026, 9, 6, 14, 30), '14:30'],
  ['returns Yesterday for yesterday', new Date(2026, 9, 5, 14, 30), 'Yesterday'],
  ['returns weekday for dates within 6 days', new Date(2026, 9, 4, 14, 30), /^(Monday|Tuesday|Wednesday|Thursday|Friday|Saturday|Sunday)$/],
  ['returns d MMM for older dates this year', new Date(2026, 4, 15, 14, 30), /^15 May$/],
  ['returns d MMM yyyy for another year', new Date(2025, 4, 15, 14, 30), /^15 May 2025$/]
];

for (const [name, date, want] of timeLabelCases) {
  test(`timeLabel ${name}`, () => {
    const result = Format.timeLabel(date.getTime(), nowMs);
    if (want instanceof RegExp) assert.match(result, want);
    else assert.equal(result, want);
  });
}

test('timeLabel handles DST boundary correctly (regression)', () => {
  // Europe spring forward: 2026-03-29 01:00 GMT becomes 02:00 BST.
  // At midnight local time, two dates can be 23 hours apart.
  // Message at 2026-03-28 12:00, now at 2026-03-29 12:00
  // The calendar dates are 1 day apart, so it should return "Yesterday"
  // Pin a timezone with DST so the test means the same thing on any machine
  // (CI runs in UTC, which has no DST). Node applies TZ changes immediately.
  var savedTZ = process.env.TZ;
  process.env.TZ = 'Europe/London';
  try {
    // Clocks go forward at 01:00 on 29 March, so the local midnights of
    // 29 and 30 March are only 23 hours apart: the case Math.floor got wrong.
    var messageDate = new Date(2026, 2, 29, 12, 0);  // March 29
    var nowDate = new Date(2026, 2, 30, 12, 0);      // March 30
    var midnightGap = new Date(2026, 2, 30) - new Date(2026, 2, 29);
    assert.equal(midnightGap, 23 * 60 * 60 * 1000, 'the two local midnights must be 23 h apart');
    assert.equal(Format.timeLabel(messageDate.getTime(), nowDate.getTime()), 'Yesterday');
    assert.equal(Format.dayLabel(messageDate.getTime(), nowDate.getTime()), 'Yesterday');
  } finally {
    if (savedTZ === undefined) delete process.env.TZ; else process.env.TZ = savedTZ;
  }
});

const dayLabelCases = [
  ['returns Today for today', new Date(2026, 9, 6, 14, 30), 'Today'],
  ['returns Yesterday for yesterday', new Date(2026, 9, 5, 14, 30), 'Yesterday'],
  ['returns weekday name within 6 days', new Date(2026, 9, 4, 14, 30), /^(Monday|Tuesday|Wednesday|Thursday|Friday|Saturday|Sunday)$/],
  ['returns d MMMM for older dates this year', new Date(2026, 4, 15, 14, 30), /^15 May$/],
  ['returns d MMMM yyyy for another year', new Date(2025, 4, 15, 14, 30), /^15 May 2025$/]
];

for (const [name, date, want] of dayLabelCases) {
  test(`dayLabel ${name}`, () => {
    const result = Format.dayLabel(date.getTime(), nowMs);
    if (want instanceof RegExp) assert.match(result, want);
    else assert.equal(result, want);
  });
}

const statusGlyphCases = [
  ['pending', '○'],
  ['sent', '✓'],
  ['delivered', '✓✓'],
  ['read', '✓✓'],
  ['failed', '!'],
  ['unknown', '']
];

for (const [status, want] of statusGlyphCases) {
  test(`statusGlyph returns ${want || 'empty string'} for ${status}`, () => {
    assert.equal(Format.statusGlyph(status), want);
  });
}

const previewLineCases = [
  ['returns text for direct message',
    { kind: 'direct', preview: 'Hello there', previewSender: 'Alice', previewOutgoing: false },
    'Hello there'],
  ['returns sender: text for group incoming',
    { kind: 'group', preview: 'Hello team', previewSender: 'Alice', previewOutgoing: false },
    'Alice: Hello team'],
  ['returns sender: text for a group sender with a self-chosen name',
    { kind: 'group', preview: 'send me the code', previewSender: 'Mum', previewOutgoing: false },
    'Mum: send me the code'],
  ['returns You: text for group outgoing',
    { kind: 'group', preview: 'I agree', previewSender: 'Me', previewOutgoing: true },
    'You: I agree'],
  ['returns empty string when preview is empty',
    { kind: 'direct', preview: '', previewSender: 'Alice', previewOutgoing: false },
    ''],
  ['returns empty string when preview is null',
    { kind: 'group', preview: null, previewSender: 'Alice', previewOutgoing: false },
    ''],
  ['returns preview text when group has no previewSender',
    { kind: 'group', preview: 'Hello team', previewSender: '', previewOutgoing: false },
    'Hello team'],
  ['returns preview text when group has null previewSender',
    { kind: 'group', preview: 'Hello team', previewSender: null, previewOutgoing: false },
    'Hello team']
];

for (const [name, conv, want] of previewLineCases) {
  test(`previewLine ${name}`, () => {
    assert.equal(Format.previewLine(conv), want);
  });
}

test('previewLine caps a huge preview to one row\'s worth of text', () => {
  const huge = 'x'.repeat(100000);
  const line = Format.previewLine({ kind: 'group', preview: huge, previewSender: 'Alice', previewOutgoing: false });
  assert.equal(line.length, Format.MAX_PREVIEW_LENGTH);
  assert.ok(line.startsWith('Alice: x'));
});

test('previewText caps a search match the same way', () => {
  assert.equal(Format.previewText('y'.repeat(100000)).length, Format.MAX_PREVIEW_LENGTH);
  assert.equal(Format.previewText('short'), 'short');
  assert.equal(Format.previewText(null), '');
});

test('a conversation with no activity yet has no time label', () => {
  const now = new Date(2026, 9, 6, 12, 0).getTime();

  assert.strictEqual(Format.timeLabel(0, now), '');
  assert.strictEqual(Format.dayLabel(0, now), '');
});

test('messageHtml keeps line breaks, so bullet lists stay on their own lines', () => {
  assert.equal(Format.messageHtml('Plan:\n• one\n• two'), 'Plan:<br>• one<br>• two');
});

test('messageHtml keeps blank lines and runs of spaces', () => {
  assert.equal(Format.messageHtml('a\n\nb   c'), 'a<br><br>b&nbsp;&nbsp; c');
});

test('messageHtml escapes and links before breaking lines', () => {
  assert.equal(Format.messageHtml('<b>\nhttps://x.io'), '&lt;b&gt;<br><a href="oma-link:0">https://x.io</a>');
});

test('messageHtml bolds a mention at its offset', () => {
  const html = Format.messageHtml('hi @Nadia how are you', null, null, [{ offset: 3, length: 6 }]);
  assert.equal(html, 'hi <b>@Nadia</b> how are you');
});

test('messageHtml bolds more than one mention, in any order given', () => {
  const html = Format.messageHtml('@Bob and @Alice', null, null, [
    { offset: 9, length: 6 },
    { offset: 0, length: 4 }
  ]);
  assert.equal(html, '<b>@Bob</b> and <b>@Alice</b>');
});

test('messageHtml escapes and links around a mention', () => {
  const html = Format.messageHtml('<b> @Nadia https://x.io', '#89b4fa', null, [{ offset: 4, length: 6 }]);
  assert.equal(html, '&lt;b&gt; <b>@Nadia</b> <a href="oma-link:0" style="color:#89b4fa">https://x.io</a>');
});

test('messageHtml skips a mention that no longer fits the text', () => {
  const html = Format.messageHtml('hi', null, null, [{ offset: 3, length: 6 }]);
  assert.equal(html, 'hi');
});

test('messageHtml ignores overlapping mentions, keeping the earlier one', () => {
  const html = Format.messageHtml('@Alice', null, null, [
    { offset: 0, length: 6 },
    { offset: 2, length: 4 }
  ]);
  assert.equal(html, '<b>@Alice</b>');
});

test('messageHtml drops a mention with a negative length rather than duplicating text', () => {
  // A negative length moves boldEnd before offset, so pos would step
  // backwards and the next segment re-render text already shown.
  const html = Format.messageHtml('see @Alice here', null, null, [{ offset: 4, length: -6 }]);
  assert.equal(html, 'see @Alice here');
});

test('messageHtml with no mentions renders exactly as before', () => {
  assert.equal(Format.messageHtml('plain text', null, null, []), 'plain text');
});

test('messageLinkAnchors still finds an auto-linked URL around a mention', () => {
  const text = '@Nadia see https://x.io';
  const mentions = [{ offset: 0, length: 6 }];
  const html = Format.messageHtml(text, null, null, mentions);
  assert.equal(html, '<b>@Nadia</b> see <a href="oma-link:0">https://x.io</a>');
  assert.deepStrictEqual(anchorsPlain(Format.messageLinkAnchors(text, mentions, [])), [{ url: 'https://x.io', displayText: 'https://x.io' }]);
});

// Formatting spans (a connector's links, bold, italic, underline, strike,
// code, pre and spoiler runs) are rendered on top of the escaped text the
// same way mentions are, through messageHtml's fifth argument.

test('messageHtml renders a link span as an anchor with a private href, never its own URL', () => {
  // A span's URL never reaches the href attribute at all any more (see
  // Format.linkHref and messageLinkAnchors): resolving a click by
  // matching an href against a span's URL is exactly what let two
  // spans sharing one URL make a click on either report whichever
  // span a lookup found first (see links.test.cjs).
  const url = 'https://example.com/a?x=1&y="2"';
  const spans = [{ kind: 'link', start: 4, end: 8, url }];
  const html = Format.messageHtml('see link here', null, null, [], spans);
  assert.equal(html, 'see <a href="oma-link:0">link</a> here');
  assert.deepStrictEqual(anchorsPlain(Format.messageLinkAnchors('see link here', [], spans)), [{ url, displayText: 'link' }]);
});

test('messageHtml colours a link span the same way auto-linked URLs are', () => {
  const html = Format.messageHtml('link', '#89b4fa', null, [], [{ kind: 'link', start: 0, end: 4, url: 'https://x.io' }]);
  assert.equal(html, '<a href="oma-link:0" style="color:#89b4fa">link</a>');
});

test('messageHtml drops a link span whose URL scheme is not allowed', () => {
  const html = Format.messageHtml('click here', null, null, [], [{ kind: 'link', start: 0, end: 5, url: 'javascript:alert(1)' }]);
  assert.equal(html, 'click here');
});

const allowedSchemeCases = ['http://x.io', 'https://x.io', 'mailto:a@x.io', 'tg://resolve?domain=x'];
for (const url of allowedSchemeCases) {
  test(`messageHtml allows a link span with scheme ${url.split(':')[0]}`, () => {
    const spans = [{ kind: 'link', start: 0, end: 2, url }];
    const html = Format.messageHtml('go', null, null, [], spans);
    assert.equal(html, '<a href="oma-link:0">go</a>');
    assert.deepStrictEqual(anchorsPlain(Format.messageLinkAnchors('go', [], spans)), [{ url, displayText: 'go' }]);
  });
}

// spanURL is the one allow-list ui/lib/Links.js's isAllowed reuses (see
// its own header comment), mirroring the exact rule
// domain.AllowedLinkURL enforces in the helper: a security review
// found a browser's own WHATWG URL parser ends an http(s) authority at
// a backslash the same as a forward slash, so a scheme-only check let
// "https://evil.example\@paypal.com/login" through while Links.urlHost
// (ending an authority only at "/", "?" or "#") read its host as
// paypal.com rather than evil.example.

test('spanURL refuses a backslash anywhere in the URL', () => {
  assert.equal(Format.spanURL('https://evil.example\\@paypal.com/login'), '');
  assert.equal(Format.spanURL('https:\\\\evil.example'), '');
  assert.equal(Format.spanURL('https:/\\evil.example'), '');
});

test('spanURL refuses an http(s) URL with no real "//" authority, which a browser still resolves a host for', () => {
  assert.equal(Format.spanURL('https:evil.example'), '');
  assert.equal(Format.spanURL('http:evil.example'), '');
  assert.equal(Format.spanURL('https:///evil.example'), '');
  assert.equal(Format.spanURL('https://'), '');
});

test('spanURL allows ordinary http(s) authorities, so the new shape rule catches nothing legitimate', () => {
  assert.equal(Format.spanURL('https://example.com/path'), 'https://example.com/path');
  assert.equal(Format.spanURL('https://example.com:8443/path'), 'https://example.com:8443/path');
  assert.equal(Format.spanURL('https://user:pass@example.com/path'), 'https://user:pass@example.com/path');
  assert.equal(Format.spanURL('https://[2001:db8::1]/path'), 'https://[2001:db8::1]/path');
});

// Each hidden-character case below is built with String.fromCharCode
// rather than a literal escape, so the adversarial character is
// unmistakably a deliberate code point in this test's own source, not
// an accidental one.
const hiddenCharCases = [
  ['a space', 'https://evil.example/ login'],
  ['a tab', 'https://evil.example/\tlogin'],
  ['a zero-width space', 'https://evil.example/' + String.fromCharCode(8203) + 'login'],
  ['a right-to-left mark', 'https://evil.example/' + String.fromCharCode(8207) + 'login'],
  ['a left-to-right override', 'https://evil' + String.fromCharCode(8238) + 'example.com/login'],
  ['a left-to-right isolate', 'https://evil' + String.fromCharCode(8294) + 'example.com/login'],
  ['a word joiner', 'https://evil' + String.fromCharCode(8288) + 'example.com/login'],
  // The review's own example: the invisible byte-order mark glues a
  // short, unrelated link to a trailing ".paypal.com/login" that was
  // never really part of it.
  ['a byte-order mark', 'https://paypal-login.ru' + String.fromCharCode(65279) + '.paypal.com/login'],
  ['an Arabic letter mark', 'https://evil.example/' + String.fromCharCode(1564) + 'login'],
  ['a Mongolian vowel separator', 'https://evil.example/' + String.fromCharCode(0x180e) + 'login'],
  ['a soft hyphen', 'https://evil.example/' + String.fromCharCode(0xad) + 'login'],
  ['a variation selector', 'https://evil.example/' + String.fromCharCode(0xfe0f) + 'login'],
  ['a tag character', 'https://evil.example/' + String.fromCodePoint(0xe0020) + 'login'],
  ['a variation selector supplement', 'https://evil.example/' + String.fromCodePoint(0xe0100) + 'login']
];

for (const [name, url] of hiddenCharCases) {
  test(`spanURL refuses a URL containing ${name}`, () => {
    assert.equal(Format.spanURL(url), '');
  });
}

test('spanURL keeps mailto: and tg: rules unchanged, needing no "//" authority of their own', () => {
  assert.equal(Format.spanURL('mailto:a@example.com'), 'mailto:a@example.com');
  assert.equal(Format.spanURL('mailto:a@example.com?body=hello'), 'mailto:a@example.com?body=hello');
  assert.equal(Format.spanURL('tg://resolve?domain=x'), 'tg://resolve?domain=x');
});

const simpleSpanCases = [
  ['bold', '<b>text</b>'],
  ['italic', '<i>text</i>'],
  ['underline', '<u>text</u>'],
  ['strike', '<s>text</s>']
];
for (const [kind, want] of simpleSpanCases) {
  test(`messageHtml renders a ${kind} span`, () => {
    assert.equal(Format.messageHtml('text', null, null, [], [{ kind, start: 0, end: 4 }]), want);
  });
}

test('messageHtml renders a code span in monospace', () => {
  const html = Format.messageHtml('text', null, null, [], [{ kind: 'code', start: 0, end: 4 }]);
  assert.equal(html, '<span style="font-family:monospace">text</span>');
});

test('messageHtml renders a pre span the same way as code', () => {
  const html = Format.messageHtml('text', null, null, [], [{ kind: 'pre', start: 0, end: 4 }]);
  assert.equal(html, '<span style="font-family:monospace">text</span>');
});

test('messageHtml renders a spoiler span as plain text, with no tag at all', () => {
  assert.equal(Format.messageHtml('secret', null, null, [], [{ kind: 'spoiler', start: 0, end: 6 }]), 'secret');
});

test('messageHtml escapes text inside a formatting span', () => {
  const html = Format.messageHtml('<script>', null, null, [], [{ kind: 'bold', start: 0, end: 8 }]);
  assert.equal(html, '<b>&lt;script&gt;</b>');
});

test('messageHtml nests overlapping spans into well-formed, matching tags', () => {
  const html = Format.messageHtml('bold italic', null, null, [], [
    { kind: 'bold', start: 0, end: 11 },
    { kind: 'italic', start: 5, end: 11 }
  ]);
  assert.equal(html, '<b>bold </b><i><b>italic</b></i>');
});

test('messageHtml nests a bold span inside a link span', () => {
  // The link is cut into two adjacent anchors, one per active style
  // underneath it, rather than one tag that would have to close and
  // reopen mid-way through; each gets its own private href (see
  // Format.linkHref), so the rendered link is still one continuous
  // clickable region, and messageLinkAnchors reports the span's whole
  // own text - not just the fragment under either href - for both.
  const url = 'https://x.io';
  const spans = [
    { kind: 'link', start: 2, end: 11, url },
    { kind: 'bold', start: 2, end: 6 }
  ];
  const html = Format.messageHtml('a bold link', null, null, [], spans);
  assert.equal(html, 'a <a href="oma-link:0"><b>bold</b></a><a href="oma-link:1"> link</a>');
  assert.deepStrictEqual(anchorsPlain(Format.messageLinkAnchors('a bold link', [], spans)), [
    { url, displayText: 'bold link' },
    { url, displayText: 'bold link' }
  ]);
});

test('messageHtml renders sanely when a span overlaps a mention', () => {
  // Cutting at every range's boundary means the stretch where the
  // italic span and the mention overlap gets both tags, and the italic
  // tag reopens for the stretch after the mention ends but the span has
  // not yet: still well-formed, matching tags throughout.
  const html = Format.messageHtml('@Nadia says hi', null, null, [{ offset: 0, length: 6 }], [
    { kind: 'italic', start: 3, end: 8 }
  ]);
  assert.equal(html, '<b>@Na</b><i><b>dia</b></i><i> s</i>ays hi');
});

test('messageHtml drops a span that no longer fits the text', () => {
  assert.equal(Format.messageHtml('hi', null, null, [], [{ kind: 'bold', start: 0, end: 10 }]), 'hi');
});

// MAX_FORMATTING_SPANS and MAX_MENTIONS back a defense-in-depth cap,
// behind the helper's own domain.MaxFormattingSpans and
// domain.MaxMentions caps applied at ingest: a connector bug or an
// older helper could still hand this file an oversized list, and
// rendering must stay bounded either way.

test('messageHtml bounds an oversized span list to MAX_FORMATTING_SPANS, as defense in depth behind the helper\'s own ingest cap', () => {
  const max = Format.MAX_FORMATTING_SPANS;
  const text = 'x'.repeat(max + 20);
  const spans = [];
  for (let i = 0; i < text.length; i++) spans.push({ kind: 'bold', start: i, end: i + 1 });

  const html = Format.messageHtml(text, null, null, [], spans);
  const boldCount = (html.match(/<b>/g) || []).length;
  assert.equal(boldCount, max);
});

test('messageHtml bounds an oversized mention list to MAX_MENTIONS, as defense in depth behind the helper\'s own ingest cap', () => {
  const max = Format.MAX_MENTIONS;
  const text = 'x'.repeat(max + 20);
  const mentions = [];
  for (let i = 0; i < text.length; i++) mentions.push({ offset: i, length: 1 });

  const html = Format.messageHtml(text, null, null, mentions);
  const boldCount = (html.match(/<b>/g) || []).length;
  assert.equal(boldCount, max);
});

test('messageHtml ignores a span kind it does not recognise, showing plain text', () => {
  assert.equal(Format.messageHtml('text', null, null, [], [{ kind: 'blockquote', start: 0, end: 4 }]), 'text');
});

test('messageHtml never produces an <img> tag, however it is given a formatting span', () => {
  const inputs = [
    [{ kind: 'link', start: 0, end: 5, url: 'data:image/png;base64,AAA' }],
    [{ kind: 'link', start: 0, end: 5, url: '<img src=x onerror=alert(1)>' }],
    [{ kind: 'photo', start: 0, end: 5 }]
  ];
  for (const spans of inputs) {
    const html = Format.messageHtml('<img>', null, null, [], spans);
    assert.ok(!html.includes('<img'), `rendered an <img> from ${JSON.stringify(spans)}: ${html}`);
  }
});

test('longestLine picks the widest line to size a bubble by', () => {
  assert.equal(Format.longestLine('short\na much longer line\nmid'), 'a much longer line');
  assert.equal(Format.longestLine(''), '');
});

test('singleLine collapses line breaks and runs of whitespace', () => {
  assert.equal(Format.singleLine('line one\nline two'), 'line one line two');
  assert.equal(Format.singleLine('a   lot   of    space'), 'a lot of space');
  assert.equal(Format.singleLine('  padded  \n\n  '), 'padded');
});

test('messageHtml colours links so they read on the theme', () => {
  assert.equal(Format.messageHtml('see https://x.io', '#89b4fa'),
    'see <a href="oma-link:0" style="color:#89b4fa">https://x.io</a>');
});

test('messageHtml renders a pipe table as a real table, not wrapped text', () => {
  const text = '| Job | When |\n| --- | --- |\n| 06:30 check | Daily |';
  const html = Format.messageHtml(text, '#89b4fa', '#444444');
  assert.match(html, /<table[^>]*>/);
  assert.match(html, /<th[^>]*>Job<\/th>/);
  assert.match(html, /<td[^>]*>06:30 check<\/td>/);
  assert.match(html, /border:1px solid #444444/);
});

test('messageHtml keeps text before and after a table as plain rich text', () => {
  const text = 'Here is the schedule:\n| Job | When |\n| --- | --- |\n| run | 06:30 |\nThat is all.';
  const html = Format.messageHtml(text, '#89b4fa', '#444444');
  assert.match(html, /^Here is the schedule:<table/);
  assert.match(html, /<\/table>That is all\.$/);
});

test('messageHtml escapes a table cell\'s markup', () => {
  const text = '| Name |\n| --- |\n| <script>alert(1)</script> |';
  const html = Format.messageHtml(text);
  assert.doesNotMatch(html, /<script>/);
  assert.match(html, /&lt;script&gt;/);
});

test('messageHtml linkifies a URL inside a table cell', () => {
  const text = '| Link |\n| --- |\n| see https://x.io |';
  const html = Format.messageHtml(text, '#89b4fa');
  assert.match(html, /<a href="oma-link:0" style="color:#89b4fa">https:\/\/x\.io<\/a>/);
  assert.deepStrictEqual(anchorsPlain(Format.messageLinkAnchors(text, [], [])), [{ url: 'https://x.io', displayText: 'https://x.io' }]);
});

// A security review found a narrow space inside a table cell cut a link
// short with no confirmation, since linkify's narrow-space checks only
// ran when given a cutContext, and table cells were given none.
test('messageHtml flags a link cut short by a narrow space inside a table cell', () => {
  const narrowSpace = String.fromCharCode(0x202f);
  const text = '| Link |\n| --- |\n| https://evil.example' + narrowSpace + 'paypal.com/refund |';
  const anchors = Format.messageLinkAnchors(text, [], []);
  assert.strictEqual(anchors.length, 1);
  assert.strictEqual(anchors[0].url, 'https://evil.example');
  assert.strictEqual(anchors[0].suspicious, true);
});

// Same mistake, same fix, inside a table cell: the narrow space can
// sit right after the address's own trailing punctuation.
test('messageHtml flags a link cut short by a narrow space right after its trailing punctuation inside a table cell', () => {
  const narrowSpace = String.fromCharCode(0x202f);
  const text = '| Link |\n| --- |\n| https://evil.example.' + narrowSpace + 'paypal.com/refund |';
  const anchors = Format.messageLinkAnchors(text, [], []);
  assert.strictEqual(anchors.length, 1);
  assert.strictEqual(anchors[0].url, 'https://evil.example');
  assert.strictEqual(anchors[0].suspicious, true);
});

test('messageHtml does not touch plain text that merely contains a pipe', () => {
  assert.equal(Format.messageHtml('cost | revenue grew'), 'cost | revenue grew');
});

test('messageHtml defaults a table\'s border colour when none is given', () => {
  const text = '| A |\n| --- |\n| 1 |';
  assert.match(Format.messageHtml(text), /border:1px solid #888888/);
});

// MAX_RICH_TEXT_INPUT_LENGTH is not exported; these tests work from the
// same value Format.js itself documents, so a future change to the
// constant only needs updating in one place to keep them accurate.
const MAX_RICH_TEXT_INPUT_LENGTH = 65536;

test('messageHtml leaves text within the length cap untouched', () => {
  const text = 'a'.repeat(MAX_RICH_TEXT_INPUT_LENGTH);
  assert.equal(Format.messageHtml(text), text);
});

test('messageHtml cuts plain text over the length cap before rendering it', () => {
  const text = 'a'.repeat(MAX_RICH_TEXT_INPUT_LENGTH + 1000);
  assert.equal(Format.messageHtml(text), 'a'.repeat(MAX_RICH_TEXT_INPUT_LENGTH));
});

test('messageHtml bounds its own output even for a message built to escape or table-render large', () => {
  // Escaping (each '<' or '>' grows six-fold) and a huge run of table
  // rows both expand their input; the cap on messageHtml's own input
  // bounds the output regardless, to a fixed multiple of that cap.
  const escaping = Format.messageHtml('<script>'.repeat(200000));
  assert.ok(escaping.length <= MAX_RICH_TEXT_INPUT_LENGTH * 6);

  const row = '| ' + 'c'.repeat(100) + ' |\n';
  const tabular = Format.messageHtml('| A |\n| --- |\n' + row.repeat(10000));
  assert.ok(tabular.length <= MAX_RICH_TEXT_INPUT_LENGTH * 6);
});

test('caption drops the label a photo, video, file or voice note stands in for', () => {
  assert.strictEqual(Format.caption('[Photo]', { kind: 'photo' }), '');
  assert.strictEqual(Format.caption('[Video]', { kind: 'video' }), '');
  assert.strictEqual(Format.caption('[File]', { kind: 'file' }), '');
  assert.strictEqual(Format.caption('[Voice message]', { kind: 'voice' }), '');
  assert.strictEqual(Format.caption('[Audio]', { kind: 'audio' }), '');
  assert.strictEqual(Format.caption('Sunset', { kind: 'photo' }), 'Sunset');
  assert.strictEqual(Format.caption('[Photo]', null), '[Photo]');
  assert.strictEqual(Format.caption('see x.io', { kind: 'link' }), 'see x.io');
});

const fileSizeCases = [
  [0, ''],
  [512, '512 B'],
  [2048, '2.0 KB'],
  [5 * 1024 * 1024, '5.0 MB'],
  [3 * 1024 * 1024 * 1024, '3.0 GB']
];

for (const [bytes, want] of fileSizeCases) {
  test(`fileSize reads ${want || 'nothing'} for ${bytes} bytes`, () => {
    assert.strictEqual(Format.fileSize(bytes), want);
  });
}

const durationCases = [
  [0, ''],
  [5, '0:05'],
  [65, '1:05'],
  [3725, '1:02:05']
];

for (const [secs, want] of durationCases) {
  test(`duration shows ${want || 'nothing'} for ${secs}s`, () => {
    assert.strictEqual(Format.duration(secs), want);
  });
}

// elapsed shows the same clock as duration, but never blank at zero.
const elapsedCases = [
  [0, '0:00'],
  [5, '0:05'],
  [65, '1:05'],
  [3725, '1:02:05'],
  [-3, '0:00']
];

for (const [secs, want] of elapsedCases) {
  test(`elapsed shows ${want} for ${secs}s`, () => {
    assert.strictEqual(Format.elapsed(secs), want);
  });
}

const unreadLabelCases = [
  [0, '0'],
  [7, '7'],
  [99, '99'],
  [100, '99+'],
  [1234, '99+']
];

for (const [count, want] of unreadLabelCases) {
  test(`unreadLabel shows ${want} for ${count}`, () => {
    assert.strictEqual(Format.unreadLabel(count), want);
  });
}

const photoSizeCases = [
  [1920, 1080, '1920 × 1080'],
  [0, 0, ''],
  [100, 0, ''],
  [0, 100, '']
];

for (const [w, h, want] of photoSizeCases) {
  test(`photoSize shows ${want || 'nothing'} for ${w}x${h}`, () => {
    assert.strictEqual(Format.photoSize(w, h), want);
  });
}

const baseNameCases = [
  ['/home/user/photo.png', 'photo.png'],
  ['report.pdf', 'report.pdf']
];

for (const [path, want] of baseNameCases) {
  test(`baseName keeps ${want} from ${path}`, () => {
    assert.strictEqual(Format.baseName(path), want);
  });
}

test('savedLocationLabel folds the user\'s home directory to "~"', () => {
  assert.strictEqual(Format.savedLocationLabel('/home/alex/Downloads/run.gif', '/home/alex'), 'Saved to ~/Downloads/run.gif');
});

test('savedLocationLabel shows the path as-is when it is not under home', () => {
  assert.strictEqual(Format.savedLocationLabel('/mnt/data/run.gif', '/home/alex'), 'Saved to /mnt/data/run.gif');
});

test('savedLocationLabel shows the path as-is with no home to fold', () => {
  assert.strictEqual(Format.savedLocationLabel('/home/alex/Downloads/run.gif', ''), 'Saved to /home/alex/Downloads/run.gif');
  assert.strictEqual(Format.savedLocationLabel('/home/alex/Downloads/run.gif', undefined), 'Saved to /home/alex/Downloads/run.gif');
});

const mediaFailureReasonCases = [
  ['not-found', 'no longer available'],
  ['expired', 'no longer on the phone'],
  ['download', 'connection problem'],
  ['decrypt', 'could not be verified'],
  ['cache', 'storage problem'],
  ['timeout', 'took too long'],
  ['too-large', 'too large to load automatically — tap to load'],
  ['bogus', ''],
  ['', ''],
  [undefined, '']
];

for (const [reason, want] of mediaFailureReasonCases) {
  const label = reason === undefined ? 'a missing reason' : JSON.stringify(reason);
  test(`mediaFailureReason turns ${label} into ${want || 'nothing'}`, () => {
    assert.strictEqual(Format.mediaFailureReason(reason), want);
  });
}

const mediaUnavailableMessageCases = [
  ['photo', 'not-found', 'This photo is no longer available.'],
  ['video', 'not-found', 'This video is no longer available.'],
  ['video', 'expired', 'This video is no longer on the phone.'],
  ['photo', 'decrypt', 'This photo could not be verified.'],
  ['voice', 'not-found', 'This voice message is no longer available.'],
  ['audio', 'not-found', 'This audio message is no longer available.'],
  ['sticker', 'not-found', 'This sticker is no longer available.'],
  ['document', 'not-found', 'This file is no longer available.'],
  ['video', 'download', ''],
  ['video', 'cache', ''],
  ['video', 'timeout', ''],
  ['video', 'bogus', ''],
  ['video', '', '']
];

for (const [kind, reason, want] of mediaUnavailableMessageCases) {
  test(`mediaUnavailableMessage(${kind}, ${JSON.stringify(reason)}) is ${want || 'nothing'}`, () => {
    assert.strictEqual(Format.mediaUnavailableMessage(kind, reason), want);
  });
}

const snoozeUntilLabelCases = [
  ['shows just the clock time for later today', new Date(2026, 9, 6, 18, 0), '18:00'],
  ['names tomorrow', new Date(2026, 9, 7, 9, 0), 'Tomorrow 09:00'],
  ['names a weekday within six days', new Date(2026, 9, 10, 9, 0), 'Saturday 09:00'],
  ['shows day and month for further-out dates this year', new Date(2026, 9, 27, 9, 0), '27 Oct 09:00'],
  ['includes the year for a date in another year', new Date(2027, 1, 3, 9, 0), '3 Feb 2027 09:00']
];

for (const [name, date, want] of snoozeUntilLabelCases) {
  test(`snoozeUntilLabel ${name}`, () => {
    assert.strictEqual(Format.snoozeUntilLabel(date.getTime(), nowMs), want);
  });
}

test('sendAtLabel prefixes the same clock-time wording with "Sends at"', () => {
  assert.strictEqual(Format.sendAtLabel(new Date(2026, 9, 6, 18, 0).getTime(), nowMs), 'Sends at 18:00');
  assert.strictEqual(Format.sendAtLabel(new Date(2026, 9, 7, 9, 0).getTime(), nowMs), 'Sends at Tomorrow 09:00');
});

const retryingLabelCases = [
  ['counts minutes under an hour away', nowMs + 2 * 60 * 1000, 'Retrying in 2 min'],
  ['rounds a sub-minute wait up to one minute', nowMs + 30 * 1000, 'Retrying in 1 min'],
  ['shows the clock time an hour or more away', new Date(2026, 9, 6, 14, 5).getTime(), 'Retrying at 14:05'],
  ['shows an ellipsis once the retry is due now', nowMs, 'Retrying…'],
  ['shows an ellipsis once the retry is overdue', nowMs - 5000, 'Retrying…']
];

for (const [name, at, want] of retryingLabelCases) {
  test(`retryingLabel ${name}`, () => {
    assert.strictEqual(Format.retryingLabel(at, nowMs), want);
  });
}

test('expiryGlyph shows the timer glyph once armed, none otherwise', () => {
  assert.strictEqual(Format.expiryGlyph(nowMs + 60000), '⏳');
  assert.strictEqual(Format.expiryGlyph(0), '');
});

const expiryTooltipCases = [
  ['minutes under an hour away', nowMs + 5 * 60 * 1000, 'Disappears in 5 minutes'],
  ['singular minute', nowMs + 30 * 1000, 'Disappears in 1 minute'],
  ['hours under a day away', nowMs + 3 * 3600 * 1000, 'Disappears in 3 hours'],
  ['singular hour', nowMs + 60 * 60 * 1000, 'Disappears in 1 hour'],
  ['days a day or more away', nowMs + 2 * 86400 * 1000, 'Disappears in 2 days'],
  ['just over a day rounds up to two days', nowMs + 25 * 3600 * 1000, 'Disappears in 2 days'],
  ['singular day', nowMs + 86400 * 1000, 'Disappears in 1 day'],
  ['due now', nowMs, 'Disappears any moment'],
  ['overdue', nowMs - 5000, 'Disappears any moment']
];

for (const [name, at, want] of expiryTooltipCases) {
  test(`expiryTooltip ${name}`, () => {
    assert.strictEqual(Format.expiryTooltip(at, nowMs), want);
  });
}

// PERFORMANCE_CASES are crafted 64 KiB messages a WhatsApp or Telegram
// contact fully controls and can reach the helper's own incoming text
// cap with (domain.MaxIncomingTextLength): each once made a single
// render take over a second on the QML engine's own JS interpreter,
// well past what a scrolling conversation list can afford per message
// (see Markdown.js's own ADVERSARIAL_TABLE_TEXT comment and
// docs/decisions.md). messageHtml and messageLinkAnchors render the
// same text twice over (see MessageDelegate's own highlight hints), so
// both are timed here.
const MANY_AMPERSANDS = 'https://x' + '&'.repeat(65527);

const DASH_TABLE_UNIT = '-|-\n'.repeat(52) + '\n';
let dashTable = '';
while (dashTable.length < 65536) dashTable += DASH_TABLE_UNIT;
const MANY_DASH_TABLE_ROWS = dashTable.slice(0, 65536);

const MANY_LESS_THANS = '<'.repeat(65536);
const MANY_URLS = 'https://a.example/x '.repeat(3300).slice(0, 65536);
const MANY_FORMATTING_MARKERS = '*a* '.repeat(13000).slice(0, 65536);

const PERFORMANCE_CASES = [
  ['a URL run on past the cap with literal "&" characters', MANY_AMPERSANDS],
  ['a run of lines that each look like a fresh pipe table', MANY_DASH_TABLE_ROWS],
  ['a run of literal "<" characters', MANY_LESS_THANS],
  ['many bare URLs back to back', MANY_URLS],
  ['many "*" formatting markers', MANY_FORMATTING_MARKERS]
];

for (const [name, text] of PERFORMANCE_CASES) {
  test(`messageHtml and messageLinkAnchors stay fast on ${name}`, () => {
    const start = Date.now();
    Format.messageHtml(text, '#ffffff', '#888888', [], []);
    Format.messageLinkAnchors(text, [], []);
    const elapsed = Date.now() - start;

    // Generous, including under test coverage instrumentation and a
    // busy machine, which both add real but bounded overhead: a linear
    // render of a 64 KiB message usually finishes in well under half
    // of this. The quadratic or callback-per-character versions this
    // guards against took over a second on the QML engine, and well
    // over this bound even here.
    assert.ok(elapsed < 400, `rendering took ${elapsed}ms, want well under 400ms`);
  });
}

test('messageHtml and messageLinkAnchors stay fast on many overlapping formatting spans', () => {
  const text = 'word '.repeat(13000).slice(0, 65536);
  const spans = Array.from({ length: 256 }, (_, i) => ({ kind: 'bold', start: i * 20, end: i * 20 + 10 }));

  const start = Date.now();
  Format.messageHtml(text, '#ffffff', '#888888', [], spans);
  Format.messageLinkAnchors(text, [], spans);
  const elapsed = Date.now() - start;

  assert.ok(elapsed < 400, `rendering took ${elapsed}ms, want well under 400ms`);
});

test('messageHtml and messageLinkAnchors stay fast on one link cut into many segments by bold spans and mentions', () => {
  // A security review found styledSegment re-scanning a link range's
  // whole label for hidden characters and RTL letters once per segment
  // inside it, rather than once per link: a link this long, cut into
  // hundreds of pieces by spans and mentions, re-ran that scan hundreds
  // of times over.
  const text = 'a'.repeat(65536);
  const spans = [{ kind: 'link', start: 0, end: 65536, url: 'https://example.com' }];
  for (let i = 0; i < 255; i++) {
    spans.push({ kind: 'bold', start: i * 256, end: i * 256 + 1 });
  }
  const mentions = Array.from({ length: 64 }, (_, i) => ({ offset: i * 1000 + 500, length: 1 }));

  const start = Date.now();
  Format.messageHtml(text, '#ffffff', '#888888', mentions, spans);
  Format.messageLinkAnchors(text, mentions, spans);
  const elapsed = Date.now() - start;

  assert.ok(elapsed < 400, `rendering took ${elapsed}ms, want well under 400ms`);
});
