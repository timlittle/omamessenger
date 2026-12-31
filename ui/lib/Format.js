.pragma library
.import "Markdown.js" as Markdown

// Text formatting for the conversation list and message view: HTML escaping
// and links, pipe tables (via Markdown.js), search highlights, initials,
// time labels, status glyphs and the automatic-retry countdown.

var DAY_NAMES = ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday'];
var MONTHS = ['January', 'February', 'March', 'April', 'May', 'June', 'July',
  'August', 'September', 'October', 'November', 'December'];

// STATUS_GLYPHS are the delivery marks shown after an outgoing message.
var STATUS_GLYPHS = { pending: '○', sent: '✓', delivered: '✓✓', read: '✓✓', failed: '!' };

// MAX_RICH_TEXT_INPUT_LENGTH bounds how much of a message's own text
// messageHtml ever turns into rich text, in UTF-16 code units (the
// same unit a JavaScript string already indexes by). A generous match
// for the helper's own incoming cap (domain.MaxIncomingTextLength, 64
// KiB), kept here independently since this file has no way to import
// a Go constant - the same two-independently-maintained-but-matching
// pair Links.js's own allow-list and domain.AllowedLinkURL already
// are. Cutting the plain input first, before any escaping, linkifying
// or table rendering runs over it, means the HTML this file builds is
// always bounded by a predictable multiple of this cap: never a raw
// cut through the middle of a tag, which slicing the finished HTML
// itself could otherwise produce.
var MAX_RICH_TEXT_INPUT_LENGTH = 65536;

// MAX_FORMATTING_SPANS and MAX_MENTIONS bound how many formatting spans
// and mentions messageHtml ever turns into rich text, as defense in
// depth behind the helper's own domain.MaxFormattingSpans and
// domain.MaxMentions caps, applied once at ingest: a connector bug or
// an older helper could still hand this file a longer list than that,
// and styledHtml's own per-boundary work (see its own comment) must
// stay bounded either way. Kept here independently, the same two-
// independently-maintained-but-matching pair MAX_RICH_TEXT_INPUT_LENGTH's
// own comment describes, since this file has no way to import a Go
// constant.
var MAX_FORMATTING_SPANS = 256;
var MAX_MENTIONS = 64;

// URL_PATTERN matches http(s) links in escaped text. Entities such as
// &amp; may appear inside a link; any other '&', '<', '"' or whitespace
// ends it. Whitespace is listed out rather than \s, which would also end
// a link at an invisible byte-order mark and link only the part before it.
var URL_PATTERN =/https?:\/\/[^\u0009\u000a\u000b\u000c\u000d\u0020\u00a0\u1680\u2028\u2029\u202f\u205f\u3000\u2000-\u200a<\x22&]*(?:&(?:amp|lt|quot|#\d+|#x[0-9a-fA-F]+);[^\u0009\u000a\u000b\u000c\u000d\u0020\u00a0\u1680\u2028\u2029\u202f\u205f\u3000\u2000-\u200a<\x22&]*)*/g;

// LINK_HREF_SCHEME marks an anchor href this file wrote itself, naming
// that anchor's own position in the ordered list messageLinkAnchors
// returns, rather than the URL it goes to. Qt's onLinkActivated hands a
// click back only as the clicked anchor's own href: two anchors that
// carry the same real URL would otherwise write that identical href
// twice, and the one thing Qt reports could never tell them apart - the
// gap a sender can abuse by giving two spans the same URL and different
// visible text (see Links.js's own header comment). A private, numbered
// href per anchor means a click always names its own exact anchor,
// never one that merely happens to share its destination.
var LINK_HREF_SCHEME = 'oma-link:';

// linkHref returns the href this file writes for the index-th anchor in
// an anchors list (see the anchors parameter throughout this file): a
// value no sender-controlled text or URL can ever produce, since every
// scheme this file allows a real link to use (see LINK_SCHEMES) is
// checked before this runs and none of them is this one.
function linkHref(index) {
  return LINK_HREF_SCHEME + index;
}

// linkIndexFromHref returns the anchor index href names, or -1 when
// href was never written by linkHref: a caller must never resolve an
// unrecognised href to some anchor by accident, so this only ever
// answers "exactly this one" or "none at all".
function linkIndexFromHref(href) {
  if (typeof href !== 'string' || !href.startsWith(LINK_HREF_SCHEME)) {
    return -1;
  }

  const suffix = href.slice(LINK_HREF_SCHEME.length);
  return /^\d+$/.test(suffix) ? Number(suffix) : -1;
}

// escapeHtml makes text safe to show as rich text.
function escapeHtml(text) {
  return text.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
}

// NAMED_ENTITY_VALUES is the plain character each short entity unescapeHtml
// decodes to.
var NAMED_ENTITY_VALUES = { amp: '&', lt: '<', gt: '>', quot: '"' };

// ENTITY_NAME_PATTERN matches one entity's own body, anchored so it must
// cover the whole string between "&" and ";": used only on the short
// slice unescapeHtml already found between those two characters, never
// run over the whole message, so an unanchored version's own backtracking
// cost never applies here.
var ENTITY_NAME_PATTERN = /^(?:amp|lt|gt|quot|#\d+|#x[0-9a-fA-F]+)$/;

// decodeEntityBody turns one entity's body (the text between "&" and ";",
// without either) into the character it names, or null when body is not
// one of the entities escapeHtml writes or a valid numeric reference, so
// the caller can leave an unrecognised "&...;" run exactly as written.
function decodeEntityBody(body) {
  const named = NAMED_ENTITY_VALUES[body];
  if (named) return named;
  if (!ENTITY_NAME_PATTERN.test(body)) return null;

  const isHex = body[1] === 'x' || body[1] === 'X';
  const codePoint = parseInt(isHex ? body.slice(2) : body.slice(1), isHex ? 16 : 10);
  // A numeric entity outside Unicode's own range (0 to 0x10FFFF), or
  // naming one of the surrogate code points (0xD800-0xDFFF, never a
  // real character on their own, only halves of a UTF-16 pair) is
  // never a sender's real character; leave it as written rather
  // than letting String.fromCodePoint produce an unpaired surrogate,
  // which is invalid UTF-16 and can desync later indexing.
  if (codePoint < 0 || codePoint > 0x10ffff || (codePoint >= 0xd800 && codePoint <= 0xdfff)) return null;
  return String.fromCodePoint(codePoint);
}

// unescapeHtml reverses escapeHtml, so a link opens the URL the sender
// sent. A single forward scan for '&' and the ';' that might close it,
// the same shape as splitEntities and stripAsides below, rather than
// String.replace with a callback: a callback runs once per entity found,
// and a message built almost entirely of entities (every raw '&' becomes
// one once escapeHtml has run over it) once made that callback overhead
// the dominant cost of rendering a long message.
function unescapeHtml(text) {
  if (text.indexOf('&') === -1) {
    return text;
  }

  let out = '';
  let start = 0;
  let i = 0;
  while (i < text.length) {
    if (text[i] !== '&') {
      i++;
      continue;
    }

    const semicolon = text.indexOf(';', i + 1);
    if (semicolon === -1) {
      // No ';' after this '&' means none for any later '&' either.
      break;
    }

    const decoded = decodeEntityBody(text.slice(i + 1, semicolon));
    if (decoded === null) {
      // Not a real entity: keep scanning right after the '&', so a
      // literal '&' followed later by a genuine entity is still found.
      i++;
      continue;
    }

    out += text.slice(start, i) + decoded;
    i = semicolon + 1;
    start = i;
  }

  return out + text.slice(start);
}

// TRAILING_LINK_PUNCTUATION is what linkify leaves outside a link's end.
var TRAILING_LINK_PUNCTUATION = '.,;:!?)';

// splitTrailingPunctuation returns [url, trailing punctuation]. A loop, not a
// regex, which would take quadratic time on a long run of punctuation.
function splitTrailingPunctuation(match) {
  let end = match.length;
  while (end > 0 && TRAILING_LINK_PUNCTUATION.includes(match[end - 1])) {
    end--;
  }

  return [match.slice(0, end), match.slice(end)];
}

// codeRange returns a regex character-class fragment "<char>-<char>"
// for the two code points, built with String.fromCharCode rather than
// a \u escape: this file's own no-literal-invisible-character rule
// (see tests/unit/no-hidden-characters.test.cjs) covers these ranges
// too, since several are themselves invisible or bidi characters.
function codeRange(from, to) {
  return String.fromCharCode(from) + '-' + String.fromCharCode(to);
}

// codePointRange is codeRange's counterpart for a character outside
// the Basic Multilingual Plane (Adlam, say): a \u{...}-\u{...} escape,
// valid only in a regex with the 'u' flag, since String.fromCharCode
// cannot name a code point above 0xFFFF.
function codePointRange(from, to) {
  return '\\u{' + from.toString(16) + '}-\\u{' + to.toString(16) + '}';
}

// RTL_LETTER matches a character from a whole right-to-left Unicode
// block (Hebrew, Arabic and its extensions and supplements, Syriac,
// Thaana, NKo, Samaritan, Mandaic, the Arabic presentation forms, and
// every right-to-left block outside the Basic Multilingual Plane) -
// never a bidi control character, which BIDI_OR_FORMAT_CHAR already
// catches - that can reorder how the rest of a URL reads once mixed
// with its own left-to-left punctuation. Whole regions rather than a
// block-by-block list, so a right-to-left script this file has not
// named individually still gets caught (a security review found a
// supplementary-plane gap in an earlier, block-by-block version).
var RTL_LETTER = new RegExp('[' +
  codeRange(0x0590, 0x08FF) +
  codeRange(0xFB1D, 0xFDFF) +
  codeRange(0xFE70, 0xFEFF) +
  codePointRange(0x10800, 0x10FFF) +
  codePointRange(0x1E800, 0x1EFFF) +
  ']', 'u');

// NARROW_SPACE_CHAR matches a Unicode space outside the plain ASCII
// one: it renders almost invisibly, so a URL cut short at one with
// more URL-shaped text continuing right after it can read as a single,
// uninterrupted destination even though only the part before the space
// was actually linked.
var NARROW_SPACE_CHAR = new RegExp('[' +
  String.fromCharCode(0x00A0) + String.fromCharCode(0x1680) +
  String.fromCharCode(0x2028) + String.fromCharCode(0x2029) +
  String.fromCharCode(0x202F) + String.fromCharCode(0x205F) +
  String.fromCharCode(0x3000) + codeRange(0x2000, 0x200A) +
  ']');

// cutByHairSpace reports whether a narrow or unusual space sits right
// after pos in the whole raw message text, with more of what reads as
// the same URL-shaped run immediately following it (continuesLookup,
// see continuesURLTokenLookup): almost invisible, so the run reads as
// one continuous destination even though only the part before the
// space was actually linked. Always checked against the whole message
// and an absolute offset, never a fragment a mention or formatting
// span happened to cut the message into, so where a sender places that
// boundary relative to the space can no longer hide the other half
// (see docs/decisions.md).
function cutByHairSpace(text, pos, continuesLookup) {
  return NARROW_SPACE_CHAR.test(text[pos] || '') && continuesLookup[pos + 1];
}

// cutByHairSpaceBefore is cutByHairSpace's mirror for an anchor's own
// start: true when the character right before pos is a narrow space
// that itself follows more URL-shaped text, so the anchor is really
// the second half of one run the space only looks like it broke.
function cutByHairSpaceBefore(text, pos) {
  return pos > 1 && NARROW_SPACE_CHAR.test(text[pos - 1]) && URL_TOKEN_CHAR.test(text[pos - 2]);
}

// lineStartOffsets returns, for every line text.split('\n') would give,
// the raw offset where that line begins: lineStartOffsets(text)[i] is
// where line i starts. One forward pass, so renderMessage can place a
// Markdown.splitTables part's own raw start without re-scanning text
// for each one.
function lineStartOffsets(text) {
  const offsets = [0];
  for (let i = 0; i < text.length; i++) {
    if (text[i] === '\n') {
      offsets.push(i + 1);
    }
  }
  return offsets;
}

// cellCutContext builds linkify's cutContext for one table cell, from
// the cell's own escaped text alone: a table cell's narrow-space check
// must never cross a cell boundary (see Markdown.tableHtml), so fullText
// here is only this cell's own raw text, never the whole message.
function cellCutContext(escapedCell) {
  const rawCell = unescapeHtml(escapedCell);
  return { fullText: rawCell, continuesLookup: continuesURLTokenLookup(rawCell), fragmentRawStart: 0 };
}

// linkify turns http(s) URLs in escaped text into anchors, in color when
// given, adding one {url, displayText, suspicious} entry to anchors for each
// (see messageLinkAnchors). The href is the anchor's index (see linkHref);
// the url is unescaped. suspicious means a caller must confirm before
// opening: the message hides a format character, the URL itself carries a
// hidden or unusual character or a real RTL letter, or - when cutContext is
// given - it was cut short by a span, mention or table-free render
// boundary, or a narrow space, with more of what reads as the same URL
// right after it, or the mirror of that at its own start (see
// docs/decisions.md). cutContext is {fullText, continuesLookup,
// fragmentRawStart}: fullText is the whole raw message for an ordinary
// fragment (never just this escaped piece, so a formatting boundary a
// sender places on or after a narrow space can no longer hide the other
// half), or just the cell's own raw text for a table cell (see
// cellCutContext and Markdown.tableHtml), which keeps the narrower,
// table-only rule: no cut check across a cell boundary, own-text checks
// only. continuesLookup is continuesURLTokenLookup(fullText), and
// fragmentRawStart is this fragment's own raw offset into fullText (0
// for a table cell, since fullText is already just that cell).
// boundaryContinues and cutAtStart are the caller's own verdict,
// using that same fullText and continuesLookup, on whether a URL-shaped
// run genuinely continues past this fragment's own end or start - the
// gate that keeps a URL ending on an ordinary delimiter such as '>' from
// being flagged just because another character happens to follow it.
function linkify(escaped, color, anchors = [], hiddenCharAnywhere = false, cutContext = null, boundaryContinues = false, cutAtStart = false) {
  const style = color ? ` style="color:${color}"` : '';
  let consumedEscaped = 0;
  let consumedRaw = cutContext ? cutContext.fragmentRawStart : 0;

  return escaped.replace(URL_PATTERN, (match, offset) => {
    // Trimming on match itself would let the scan read an HTML
    // entity's own closing ";" as sentence punctuation (TRAILING_LINK_
    // PUNCTUATION includes ";") and strip it, corrupting the decoded
    // url. Trimming the decoded raw text instead means the scan never
    // sees that ";" as anything but part of the one real character
    // (&, <, >, or ") it decodes to.
    const [rawURL, rawTrailing] = splitTrailingPunctuation(unescapeHtml(match));
    const displayURL = escapeHtml(rawURL);
    const trailing = escapeHtml(rawTrailing);
    const url = rawURL;
    const href = linkHref(anchors.length);
    const matchEnd = offset + match.length;

    let suspicious = hiddenCharAnywhere || RTL_LETTER.test(url) || HIDDEN_OR_UNUSUAL_CHAR.test(url);

    if (cutContext) {
      // Advances through the unmatched gap before this match, in raw
      // characters, once per match: the sum of every gap and match
      // across one linkify call is bounded by the fragment's own
      // length, never rescanned per anchor.
      consumedRaw += unescapeHtml(escaped.slice(consumedEscaped, offset)).length;
      const rawStart = consumedRaw;
      const rawEnd = rawStart + rawURL.length;
      consumedRaw = rawEnd + rawTrailing.length;
      consumedEscaped = matchEnd;

      const { fullText, continuesLookup } = cutContext;
      // matchEnd === escaped.length means this match ran right up to
      // where the caller's own fragment ends, not stopped by a real
      // delimiter inside it - only then does the caller's own
      // boundaryContinues verdict (did the run keep going past that
      // point, in the whole message) apply; offset === 0 is the same
      // gate for the match's own start.
      const cutAfter = (boundaryContinues && matchEnd === escaped.length) ||
        cutByHairSpace(fullText, rawEnd, continuesLookup) || cutByHairSpace(fullText, consumedRaw, continuesLookup);
      const cutBefore = (cutAtStart && offset === 0) || cutByHairSpaceBefore(fullText, rawStart);
      suspicious = suspicious || cutAfter || cutBefore;
    }

    anchors.push({ url, displayText: url, suspicious });
    return `<a href="${href}"${style}>${displayURL}</a>${trailing}`;
  });
}

// messageHtml shows a message's text as rich text, which would otherwise
// run every line together: it escapes it, links URLs, and keeps line
// breaks and runs of spaces, so lists and paragraphs keep their shape. A
// GitHub-style pipe table in the text renders as a real HTML table
// instead, with text before and after it handled as usual. Links take
// linkColor, and a table's cell borders take tableBorderColor, since a
// TextEdit has no colors of its own for either. mentions, when given,
// are the message's @-mention tokens ({offset, length} in the same
// UTF-16 units a JavaScript string already indexes by, so no
// conversion is needed here); each one renders in bold. spans, when
// given, are a connector's own formatting spans ({kind, start, end,
// url}, see styledRanges) - links, bold, italic, underline, strike,
// code, pre and spoiler - applied the same way on top of the escaped
// text. A message with mentions or spans skips table rendering, since
// neither is ordinary enough to coexist with a pipe table. text is cut
// to MAX_RICH_TEXT_INPUT_LENGTH, and mentions and spans to MAX_MENTIONS
// and MAX_FORMATTING_SPANS, all before any of this runs, so the rich
// text this builds is always bounded too, whatever the message's own
// length or entity count (see each cap's own comment). Every anchor
// this writes gets a private, numbered href rather than its own URL
// (see linkHref); messageLinkAnchors, called with the same text,
// mentions and spans, is the one place that URL - and the anchor's own
// visible text - can be read back for one, by that href's index, once
// Qt reports a click (see Links.js's resolveClickedLink).
function messageHtml(text, linkColor, tableBorderColor, mentions, spans) {
  return renderMessage(text, linkColor, tableBorderColor, mentions, spans).html;
}

// messageLinkAnchors returns, in the same left-to-right order their
// hrefs appear in messageHtml's own output for the same text, mentions
// and spans, every anchor messageHtml wrote: {url, displayText} pairs,
// where displayText is the whole formatting span's own visible text
// for a span-backed link, even when styledHtml had to cut that span
// into more than one adjoining anchor to nest another style inside it
// (see styledSegment) - never just the clicked fragment. linkColor and
// tableBorderColor never change which anchors exist or their order,
// only their on-screen color, so this runs text through the same
// render as messageHtml without them.
function messageLinkAnchors(text, mentions, spans) {
  return renderMessage(text, '', '', mentions, spans).anchors;
}

// renderMessage is messageHtml's and messageLinkAnchors' shared work:
// the exact same href-writing, anchor-collecting sweep runs for both,
// so an anchor's index can never fall out of step between the href
// messageHtml wrote for it and the entry messageLinkAnchors names for
// that same position.
function renderMessage(text, linkColor, tableBorderColor, mentions, spans) {
  const capped = text.length > MAX_RICH_TEXT_INPUT_LENGTH ? text.slice(0, MAX_RICH_TEXT_INPUT_LENGTH) : text;
  const cappedMentions = mentions && mentions.length > MAX_MENTIONS ? mentions.slice(0, MAX_MENTIONS) : mentions;
  const cappedSpans = spans && spans.length > MAX_FORMATTING_SPANS ? spans.slice(0, MAX_FORMATTING_SPANS) : spans;
  const anchors = [];

  if (cappedSpans && cappedSpans.length > 0) {
    return { html: styledHtml(capped, linkColor, cappedMentions, cappedSpans, anchors), anchors };
  }

  if (cappedMentions && cappedMentions.length > 0) {
    return { html: mentionHtml(capped, linkColor, cappedMentions, anchors), anchors };
  }

  // Table cells are not checked for a URL cut at a cell boundary.
  const hiddenCharAnywhere = BIDI_OR_FORMAT_CHAR.test(capped);
  const borderColor = tableBorderColor ?? '#888888';
  const continuesLookup = continuesURLTokenLookup(capped);
  const lineStarts = lineStartOffsets(capped);
  let lineIndex = 0;
  const html = Markdown.splitTables(capped)
    .map((part) => {
      if (part.kind === 'table') {
        // tryParseTable always consumes a header row, a separator row,
        // then one row per body row - exactly how many lines of capped
        // this table part came from.
        lineIndex += 2 + part.table.rows.length;
        return Markdown.tableHtml(part.table, escapeHtml, (cell) => linkify(cell, linkColor, anchors, hiddenCharAnywhere, cellCutContext(cell)), borderColor);
      }

      const start = lineStarts[lineIndex];
      const end = start + part.text.length;
      lineIndex += part.text.split('\n').length;
      return segmentHtml(capped, start, end, linkColor, anchors, hiddenCharAnywhere, continuesLookup);
    })
    .join('');
  return { html, anchors };
}

// LINK_SCHEMES are the URL schemes a formatting span's link may open;
// anything else a service's own link-shaped entity could carry, such as
// a custom app scheme, is dropped rather than rendered as a clickable
// link.
var LINK_SCHEMES = ['http:', 'https:', 'mailto:', 'tg:'];

// BLANK_GLYPH_CHARS is the fragment every hidden-character class below
// shares: letters that draw as empty space in common fonts rather than
// being real Unicode whitespace, so URL_PATTERN keeps them inside a
// link and \s never catches them. U+115F HANGUL CHOSEONG FILLER,
// U+1160 HANGUL JUNGSEONG FILLER, U+2800 BRAILLE PATTERN BLANK, U+3164
// HANGUL FILLER and U+FFA0 HALFWIDTH HANGUL FILLER are all filler or
// placeholder code points, never an ordinary Hangul syllable or a real
// Braille pattern, so plain Korean or Braille text is never flagged.
var BLANK_GLYPH_CHARS = '\u115F\u1160\u2800\u3164\uFFA0';

// HIDDEN_OR_UNUSUAL_CHAR matches what never belongs in a link: a backslash
// (browsers treat it as '/'), whitespace, control and invisible format
// characters, and blank-glyph letters (see BLANK_GLYPH_CHARS).
// \uDB40[\uDC00-\uDC7F] is the UTF-16 surrogate pair range for
// the tag characters (U+E0000-U+E007F); \uDB40[\uDD00-\uDDEF] is the
// variation selectors supplement (U+E0100-U+E01EF). Both share plane 14's
// one high surrogate, \uDB40. Variation selectors and tag characters are
// legitimate parts of real emoji (a heart's own U+FE0F, a subdivision
// flag's tag sequence), so they are kept here only because this regex
// checks a URL's own text, where one is still unusual, never the message
// text around it (see BIDI_OR_FORMAT_CHAR).
var HIDDEN_OR_UNUSUAL_CHAR = new RegExp('[\\\\\\s\\x00-\\x1f\\x7f\\u00AD\\u061C\\u180E\\u200B-\\u200F\\u202A-\\u202E\\u2060-\\u2064\\u2066-\\u2069\\uFE00-\\uFE0F\\uFEFF' + BLANK_GLYPH_CHARS + ']|\\uDB40[\\uDC00-\\uDC7F\\uDD00-\\uDDEF]');

// HIDDEN_CHAR_IN_LABEL matches the same invisible, bidi, control,
// blank-glyph and emoji-variation characters HIDDEN_OR_UNUSUAL_CHAR
// flags, minus the backslash and whitespace: a span link's own label
// (its Telegram text-URL entity text, say) is ordinary prose, where a
// space or a backslash is just a visible character, never something
// hiding another one behind it the way it would inside a URL's own
// text.
var HIDDEN_CHAR_IN_LABEL = new RegExp('[\\x00-\\x1f\\x7f\\u00AD\\u061C\\u180E\\u200B-\\u200F\\u202A-\\u202E\\u2060-\\u2064\\u2066-\\u2069\\uFE00-\\uFE0F\\uFEFF' + BLANK_GLYPH_CHARS + ']|\\uDB40[\\uDC00-\\uDC7F\\uDD00-\\uDDEF]');

// BIDI_OR_FORMAT_CHAR matches invisible format characters, such as a bidi
// override that can reverse how a nearby link reads, and blank-glyph
// letters (see BLANK_GLYPH_CHARS), which can make a link or the message
// around it look shorter, or entirely blank, than the text it really
// carries. Variation selectors and tag characters are deliberately
// absent: both are legitimate parts of real emoji, not hidden or
// disguising text, so a message carrying one must
// not mark every link in it suspicious (a URL carrying one inside its own
// text still is, via HIDDEN_OR_UNUSUAL_CHAR, and so is a span link's own
// label, via HIDDEN_CHAR_IN_LABEL - see linkify and styledSegment).
var BIDI_OR_FORMAT_CHAR = new RegExp('[\\u00AD\\u061C\\u180E\\u200B-\\u200F\\u202A-\\u202E\\u2060-\\u2064\\u2066-\\u2069\\uFEFF' + BLANK_GLYPH_CHARS + ']');

// URL_TOKEN_CHAR matches a character URL_PATTERN's body would consume;
// keep the two in sync with isURLTokenCode below. escapeHtml always
// turns a raw '<', '"' or '&' into an entity URL_PATTERN's body
// explicitly continues through, so this tests a single raw or escaped
// character and must not exclude any of the three: excluding them let
// a raw '&' (an ordinary query separator) or an escaped '<'/'"' entity
// break the run a boundary check needs to see as still continuing.
var URL_TOKEN_CHAR = /[^\u0009\u000a\u000b\u000c\u000d \u00A0\u1680\u2028\u2029\u202F\u205F\u3000\u2000-\u200A]/;

// URL_TOKEN_EXCLUDED_CODES are the exact code points URL_TOKEN_CHAR
// excludes, other than the \u2000-\u200A run isURLTokenCode checks with
// a range comparison: kept as a Set, not a regex, so the one check
// continuesURLTokenLookup makes per character is a hash lookup rather
// than a regex engine call, which a long message otherwise pays for
// once per character rather than once per message.
var URL_TOKEN_EXCLUDED_CODES = new Set([
  0x0009, 0x000a, 0x000b, 0x000c, 0x000d, 0x0020,
  0x00a0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000
]);

// isURLTokenCode is URL_TOKEN_CHAR's own test, rewritten against a
// character code instead of a one-character string, so
// continuesURLTokenLookup's per-character sweep never has to build a
// one-character string or invoke the regex engine for it.
function isURLTokenCode(code) {
  if (code >= 0x2000 && code <= 0x200a) return false;
  return !URL_TOKEN_EXCLUDED_CODES.has(code);
}

// continuesURLTokenLookup returns, for every position in text, whether a
// URL-shaped run continues there beyond trailing punctuation. One backward
// pass, so a render never rescans from each boundary in quadratic time.
function continuesURLTokenLookup(text) {
  const n = text.length;
  const continues = new Array(n + 1);
  continues[n] = false;
  // Whether the rest of the current run is only trailing punctuation.
  let restOfRunIsTrailingPunctuation = true;

  for (let i = n - 1; i >= 0; i--) {
    const isToken = isURLTokenCode(text.charCodeAt(i));
    restOfRunIsTrailingPunctuation = isToken
      ? TRAILING_LINK_PUNCTUATION.includes(text[i]) && restOfRunIsTrailingPunctuation
      : true;
    continues[i] = isToken && !restOfRunIsTrailingPunctuation;
  }

  return continues;
}

// hasHTTPAuthority reports whether an http(s) value has "//" and a non-empty
// host; browsers still find a host in forms like "https:evil.example".
function hasHTTPAuthority(value) {
  const rest = value.replace(/^https?:/i, '');
  if (!rest.startsWith('//')) return false;

  const first = rest.charAt(2);
  return first !== '' && first !== '/' && first !== '?' && first !== '#';
}

// spanURL returns url when its scheme is allowed, it has no hidden or unusual
// character and an http(s) URL has a host, or '' otherwise.
function spanURL(url) {
  const value = url || '';
  const match = /^[a-zA-Z][a-zA-Z0-9+.-]*:/.exec(value);
  if (!match || !LINK_SCHEMES.includes(match[0].toLowerCase())) return '';
  if (HIDDEN_OR_UNUSUAL_CHAR.test(value)) return '';

  const scheme = match[0].toLowerCase();
  const isHTTP = scheme === 'http:' || scheme === 'https:';
  return isHTTP && !hasHTTPAuthority(value) ? '' : value;
}

// STYLE_TAGS pairs a span kind with the tag styledSegment wraps it in,
// applied in this order so two active styles always nest the same way
// regardless of the order spans were given in. "code" and "pre" are
// handled separately, sharing one monospace look; "spoiler" and any
// kind this list does not name add no tag at all, so an unrecognised
// span still shows its text rather than breaking the message.
var STYLE_TAGS = [
  ['bold', 'b'],
  ['italic', 'i'],
  ['underline', 'u'],
  ['strike', 's']
];

// plainHtml escapes text and keeps its line breaks and runs of spaces,
// the same as lineHtml but without linkifying bare URLs: used inside a
// span that is already its own link, where linkify would otherwise nest
// a second, redundant link inside the first.
function plainHtml(text) {
  return escapeHtml(text).replace(/ (?= )/g, '&nbsp;').replace(/\r?\n/g, '<br>');
}

// styledRanges turns mentions and formatting spans into one list of
// {start, end, kind, url} ranges messageHtml can render: a mention
// becomes a 'bold' range, and a link span whose URL's scheme spanURL
// does not allow is dropped rather than shown as a clickable link.
// Anything that no longer fits text, such as a mention or span left
// over after an edit shortened it, is dropped too.
function styledRanges(text, mentions, spans) {
  const ranges = [];

  for (const m of mentions || []) {
    if (m.length > 0 && m.offset >= 0 && m.offset + m.length <= text.length) {
      ranges.push({ start: m.offset, end: m.offset + m.length, kind: 'bold' });
    }
  }

  for (const s of spans || []) {
    if (s.start < 0 || s.end > text.length || s.start >= s.end) {
      continue;
    }

    if (s.kind === 'link') {
      const url = spanURL(s.url);
      if (url) {
        ranges.push({ start: s.start, end: s.end, kind: 'link', url });
      }
      continue;
    }

    ranges.push({ start: s.start, end: s.end, kind: s.kind });
  }

  return ranges;
}

// styledHtml renders text with mentions bolded and formatting spans
// applied on top of it. It cuts text at every range's start and end, so
// a stretch covered by more than one range - a bold word inside a link,
// say - renders with every style active over it, rather than one tag
// closing early and leaving the markup broken. Ranges are capped by
// messageHtml's own caller before this ever runs, but it still sweeps
// the sorted boundaries once, adding and dropping ranges from a running
// active list as it goes, rather than re-filtering every range for
// every one of the boundaries in between: a message built from many
// overlapping spans does only as much work as the overlap actually
// needs, not the square of its span count. anchors collects one
// {url, displayText} entry per link anchor written, in the order
// their hrefs appear in the returned html (see linkHref and
// messageLinkAnchors).
function styledHtml(text, linkColor, mentions, spans, anchors = []) {
  const ranges = styledRanges(text, mentions, spans);
  const hiddenCharAnywhere = BIDI_OR_FORMAT_CHAR.test(text);
  if (ranges.length === 0) {
    return segmentHtml(text, 0, text.length, linkColor, anchors, hiddenCharAnywhere, continuesURLTokenLookup(text));
  }

  const bounds = boundaryPoints(text, ranges);
  const startingAt = rangesByBound(ranges, (r) => r.start);
  const endingAt = rangesByBound(ranges, (r) => r.end);
  // Computed once per render, not per boundary.
  const continuesLookup = continuesURLTokenLookup(text);
  // Keyed by link range object, so a link covered by many segments
  // (nested bold spans or mentions inside it) has its label checked once.
  const linkLabelCache = new Map();

  let html = '';
  let active = [];
  for (let i = 0; i < bounds.length - 1; i++) {
    const start = bounds[i];
    const end = bounds[i + 1];

    active = active.concat(startingAt.get(start) || []);
    html += styledSegment(text, start, end, linkColor, active, anchors, hiddenCharAnywhere, continuesLookup, linkLabelCache);

    const leaving = endingAt.get(end);
    if (leaving) {
      active = active.filter((r) => !leaving.includes(r));
    }
  }

  return html;
}

// boundaryPoints returns every distinct position ranges cuts text at -
// every range's own start and end, plus text's own start and end -
// sorted ascending once, so styledHtml's sweep never has to re-sort or
// re-scan every range per segment.
function boundaryPoints(text, ranges) {
  const points = new Set([0, text.length]);
  for (const r of ranges) {
    points.add(r.start);
    points.add(r.end);
  }

  return [...points].sort((a, b) => a - b);
}

// rangesByBound buckets ranges by boundAt(range), preserving each
// bucket's own relative order, as a Map from that position to the
// ranges starting or ending there: styledHtml's sweep looks up what to
// add to or drop from its active list at each boundary in one map read
// rather than a scan over every range.
function rangesByBound(ranges, boundAt) {
  const byBound = new Map();
  for (const r of ranges) {
    const at = boundAt(r);
    if (!byBound.has(at)) {
      byBound.set(at, []);
    }
    byBound.get(at).push(r);
  }

  return byBound;
}

// styledSegment renders text's [start, end) cut with every range active
// over it, nesting bold, italic, underline and strike in STYLE_TAGS's
// fixed order inside a link, which always wraps outermost, so two
// overlapping styles always produce well-formed, matching tags
// regardless of the order the caller listed them in. Code and pre
// share one monospace look; spoiler and any other kind add no tag,
// showing as plain text. A link's anchor gets a private, numbered href
// (see linkHref) rather than its own URL, and anchors gets one more
// {url, displayText, suspicious} entry for it - displayText is the
// link range's whole own text, so a link split by a nested style still
// reports its full visible text. suspicious is set as in linkify, here
// also when the link range ends inside what reads as a longer URL.
// linkLabelCache memoizes that per-link work (see linkLabelInfo) across
// the many segments one link range can be cut into.
function styledSegment(text, start, end, linkColor, active, anchors = [], hiddenCharAnywhere = false, continuesLookup = null, linkLabelCache = null) {
  const continues = continuesLookup || continuesURLTokenLookup(text);
  const link = active.find((r) => r.kind === 'link');
  let html = link ? plainHtml(text.slice(start, end)) : segmentHtml(text, start, end, linkColor, anchors, hiddenCharAnywhere, continues);

  if (active.some((r) => r.kind === 'code' || r.kind === 'pre')) {
    html = `<span style="font-family:monospace">${html}</span>`;
  }

  for (const [kind, tag] of STYLE_TAGS) {
    if (active.some((r) => r.kind === kind)) {
      html = `<${tag}>${html}</${tag}>`;
    }
  }

  if (link) {
    const style = linkColor ? ` style="color:${linkColor}"` : '';
    const href = linkHref(anchors.length);
    const info = linkLabelInfo(text, link, continues, hiddenCharAnywhere, linkLabelCache);
    anchors.push({ url: link.url, displayText: info.displayText, suspicious: info.suspicious });
    html = `<a href="${href}"${style}>${html}</a>`;
  }

  return html;
}

// linkLabelInfo computes a link range's displayText and whether it is
// suspicious - work that depends only on the link's own start and end,
// never on the segment being rendered - and caches the result in cache
// (keyed by the link range object) so a link cut into many segments by
// nested styles or mentions does this scan once, not once per segment.
function linkLabelInfo(text, link, continues, hiddenCharAnywhere, cache) {
  const cached = cache && cache.get(link);
  if (cached) {
    return cached;
  }

  const displayText = text.slice(link.start, link.end);
  // A link range is its own boundary (the sender's own span, not a
  // regex's natural stopping point), so both ends are checked
  // unconditionally: URL text running into either end, or a narrow
  // space with more URL-shaped text past it, means the span is part
  // of a longer URL (see linkify's own matching checks). Any RTL letter
  // in the message, not only in the label or address the sender set,
  // can lay the label out right to left and reorder what it shows.
  const cutAfter = continues[link.end] || cutByHairSpace(text, link.end, continues);
  const cutBefore = (link.start > 0 && URL_TOKEN_CHAR.test(text[link.start - 1])) || cutByHairSpaceBefore(text, link.start);
  const suspicious = hiddenCharAnywhere || cutAfter || cutBefore ||
    HIDDEN_CHAR_IN_LABEL.test(displayText) || RTL_LETTER.test(text) || RTL_LETTER.test(link.url);

  const info = { displayText, suspicious };
  if (cache) {
    cache.set(link, info);
  }
  return info;
}

// mentionHtml renders text with each mention's span wrapped in <b>,
// skipping ahead past a mention that no longer fits text (the message
// was edited to something shorter after it was sent, for instance)
// rather than mis-rendering around it. anchors collects a {url,
// displayText, suspicious} entry for every autolinked bare URL found
// along the way (see segmentHtml and messageLinkAnchors); a mention is
// never a link itself, so it adds none of its own. A mention boundary
// inside a URL marks that link suspicious.
function mentionHtml(text, linkColor, mentions, anchors = []) {
  const hiddenCharAnywhere = BIDI_OR_FORMAT_CHAR.test(text);
  const continuesLookup = continuesURLTokenLookup(text);
  const ordered = [...mentions].sort((a, b) => a.offset - b.offset);
  let html = '';
  let pos = 0;

  for (const m of ordered) {
    if (m.length <= 0 || m.offset < pos || m.offset + m.length > text.length) {
      continue;
    }

    html += segmentHtml(text, pos, m.offset, linkColor, anchors, hiddenCharAnywhere, continuesLookup);
    const boldEnd = m.offset + m.length;
    html += `<b>${segmentHtml(text, m.offset, boldEnd, linkColor, anchors, hiddenCharAnywhere, continuesLookup)}</b>`;
    pos = boldEnd;
  }

  return html + segmentHtml(text, pos, text.length, linkColor, anchors, hiddenCharAnywhere, continuesLookup);
}

// segmentHtml is lineHtml for one [start, end) stretch of the whole raw
// message text: shared by mentionHtml, styledSegment and renderMessage's
// own plain-text parts, so every caller that cuts a message into pieces
// builds its boundary flags (does a URL-shaped run reach past this
// piece's own start or end, checked once over the whole message rather
// than this piece alone) the same way, rather than each one working them
// out - and sometimes forgetting one - by hand (a security review found
// exactly that gap, a mention's own inner piece that never checked its
// own start at all).
function segmentHtml(text, start, end, linkColor, anchors, hiddenCharAnywhere, continuesLookup) {
  const cutContext = { fullText: text, continuesLookup, fragmentRawStart: start };
  const boundaryContinues = continuesLookup[end];
  const cutAtStart = start > 0 && URL_TOKEN_CHAR.test(text[start - 1]);
  return lineHtml(text.slice(start, end), linkColor, anchors, hiddenCharAnywhere, cutContext, boundaryContinues, cutAtStart);
}

// lineHtml is messageHtml's handling for a stretch of text that is not a
// table: escape it, link URLs, and keep its line breaks and runs of
// spaces. anchors collects one {url, displayText, suspicious} entry per
// autolinked URL (see linkify and messageLinkAnchors). cutContext,
// boundaryContinues and cutAtStart are linkify's own parameters, for a
// caller that knows text's place in a larger raw message (see
// segmentHtml); omitted for a table cell, which keeps linkify's
// narrower, own-text-only rule.
function lineHtml(text, linkColor, anchors = [], hiddenCharAnywhere = false, cutContext = null, boundaryContinues = false, cutAtStart = false) {
  return linkify(escapeHtml(text), linkColor, anchors, hiddenCharAnywhere, cutContext, boundaryContinues, cutAtStart)
    .replace(/ (?= )/g, '&nbsp;').replace(/\r?\n/g, '<br>');
}

// singleLine collapses a message's line breaks and runs of whitespace
// into single spaces, for showing it on one line: the reply banner above
// the composer, or a quote's preview text. Width-fitting is left to the
// caller's own eliding.
function singleLine(text) {
  return text.replace(/\s+/g, ' ').trim();
}

// longestLine returns a text's widest line, which sets a bubble's width.
function longestLine(text) {
  return text.split('\n').reduce((longest, line) => (line.length > longest.length ? line : longest), '');
}

// splitEntities splits text into alternating plain chunks and "&...;"
// entities. A scan, not a regex, which would take quadratic time on a
// run of '&' with no ';'.
function splitEntities(text) {
  const parts = [];
  let start = 0;
  let i = 0;
  while (i < text.length) {
    if (text[i] !== '&') {
      i++;
      continue;
    }

    const semicolon = text.indexOf(';', i + 1);
    if (semicolon === -1) {
      // No ';' after this '&' means none for any later '&' either.
      break;
    }

    parts.push(text.slice(start, i));
    parts.push(text.slice(i, semicolon + 1));
    i = semicolon + 1;
    start = i;
  }

  parts.push(text.slice(start));
  return parts;
}

// highlight wraps case-insensitive matches of query in <b>, never inside an
// HTML entity.
function highlight(escaped, query) {
  if (!query) {
    return escaped;
  }

  const pattern = new RegExp(query.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'), 'gi');

  return splitEntities(escaped)
    .map((part) => (part.startsWith('&') && part.endsWith(';') ? part : part.replace(pattern, '<b>$&</b>')))
    .join('');
}

// stripAsides replaces each bracketed aside such as "(Manager)" with a space.
// A scan, not a regex, for the same quadratic-time reason as splitEntities.
function stripAsides(full) {
  let out = '';
  let i = 0;
  while (i < full.length) {
    if (full[i] !== '(') {
      out += full[i];
      i++;
      continue;
    }

    const close = full.indexOf(')', i + 1);
    if (close === -1) {
      // No ')' after this '(': keep the rest as it is.
      out += full.slice(i);
      break;
    }

    out += ' ';
    i = close + 1;
  }

  return out;
}

// initials returns the first letter of the first two words, upper-cased,
// or "?" when there are none. Bracketed asides such as "(Manager)" are
// skipped, and so is punctuation, so "Sam (spotty signal)" gives "S".
// Emoji and other wide characters count as one.
function initials(name) {
  const full = name ?? '';
  const withoutAsides = stripAsides(full);
  const source = /\S/.test(withoutAsides) ? withoutAsides : full;
  const letters = source.split(/\s+/).map(firstLetter).filter((c) => c !== '').slice(0, 2).join('');

  return letters ? letters.toUpperCase() : '?';
}

// firstLetter returns a word's first character that is not punctuation,
// or "".
function firstLetter(word) {
  return Array.from(word).find((ch) => !/[!-\/:-@\[-`{-~\s]/.test(ch)) ?? '';
}

// daysAgo counts calendar days from ms to nowMs in local time. It rounds
// because a day across a daylight-saving change is 23 or 25 hours long.
function daysAgo(ms, nowMs) {
  const startOfDay = (t) => {
    const d = new Date(t);
    return new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
  };

  return Math.round((startOfDay(nowMs) - startOfDay(ms)) / 86400000);
}

// timeLabel is the time shown in the conversation list: HH:mm today, then
// Yesterday, a weekday within the week, or a short date. A conversation
// with no activity yet (time 0) has no label.
function timeLabel(ms, nowMs) {
  if (!ms) {
    return '';
  }

  const date = new Date(ms);
  if (daysAgo(ms, nowMs) === 0) {
    return `${pad(date.getHours())}:${pad(date.getMinutes())}`;
  }

  return relativeDay(ms, nowMs, MONTHS[date.getMonth()].slice(0, 3));
}

// dayLabel is the separator shown between days in a conversation: Today,
// Yesterday, a weekday within the week, or a full date.
function dayLabel(ms, nowMs) {
  if (!ms) {
    return '';
  }

  if (daysAgo(ms, nowMs) === 0) {
    return 'Today';
  }

  return relativeDay(ms, nowMs, MONTHS[new Date(ms).getMonth()]);
}

// relativeDay names a day before today: Yesterday, a weekday within the
// week, or "day month", with the year when it is not this year.
function relativeDay(ms, nowMs, month) {
  const date = new Date(ms);
  const days = daysAgo(ms, nowMs);

  if (days === 1) {
    return 'Yesterday';
  }

  if (days >= 2 && days <= 6) {
    return DAY_NAMES[date.getDay()];
  }

  const sameYear = date.getFullYear() === new Date(nowMs).getFullYear();

  return sameYear ? `${date.getDate()} ${month}` : `${date.getDate()} ${month} ${date.getFullYear()}`;
}

// snoozeUntilLabel describes when a snoozed conversation comes back:
// just the clock time for later today, otherwise the day name or date
// plus the clock time, so a dimmed row reads "Snoozed until 18:00" or
// "Snoozed until Tomorrow 09:00" at a glance. Unlike timeLabel and
// dayLabel, ms is a future time, so days ahead rather than days ago
// names the day.
function snoozeUntilLabel(ms, nowMs) {
  const date = new Date(ms);
  const clock = `${pad(date.getHours())}:${pad(date.getMinutes())}`;
  const days = -daysAgo(ms, nowMs);

  if (days <= 0) {
    return clock;
  }

  if (days === 1) {
    return `Tomorrow ${clock}`;
  }

  if (days <= 6) {
    return `${DAY_NAMES[date.getDay()]} ${clock}`;
  }

  const sameYear = date.getFullYear() === new Date(nowMs).getFullYear();
  const datePart = sameYear
    ? `${date.getDate()} ${MONTHS[date.getMonth()].slice(0, 3)}`
    : `${date.getDate()} ${MONTHS[date.getMonth()].slice(0, 3)} ${date.getFullYear()}`;

  return `${datePart} ${clock}`;
}

// sendAtLabel describes when a scheduled message sends: "Sends at 18:00" or "Sends at Mon 09:00".
function sendAtLabel(ms, nowMs) {
  return `Sends at ${snoozeUntilLabel(ms, nowMs)}`;
}

// pad writes n with at least two digits.
function pad(n) {
  return String(n).padStart(2, '0');
}

// RETRY_SOON_MS is how far ahead a scheduled retry still counts as "soon
// enough to name in minutes" rather than by the clock.
var RETRY_SOON_MS = 60 * 60 * 1000;

// retryingLabel is the quiet line shown next to "Not sent" while a
// failed outgoing message has an automatic retry scheduled: minutes
// away for one due within the hour, the clock time otherwise, or an
// ellipsis once it is due now or overdue, so a tick that lands between
// "scheduled" and "fired" never reads as a wait with no time left.
function retryingLabel(retryAtMs, nowMs) {
  const remaining = retryAtMs - nowMs;
  if (remaining <= 0) {
    return 'Retrying…';
  }

  if (remaining < RETRY_SOON_MS) {
    return `Retrying in ${Math.max(1, Math.round(remaining / 60000))} min`;
  }

  const at = new Date(retryAtMs);
  return `Retrying at ${pad(at.getHours())}:${pad(at.getMinutes())}`;
}

// statusGlyph returns the delivery mark for a status, or "" for none.
function statusGlyph(status) {
  return STATUS_GLYPHS[status] ?? '';
}

// EXPIRY_GLYPH marks a disappearing message, paired with a tooltip
// giving the time left (see expiryTooltip): a glyph alone would rely
// on colour or shape alone to carry the meaning.
var EXPIRY_GLYPH = '⏳';

// expiryGlyph returns the disappearing-message glyph once expiresAt is
// armed, or "" for a message with no timer, or one not yet armed.
function expiryGlyph(expiresAt) {
  return expiresAt > 0 ? EXPIRY_GLYPH : '';
}

// expiryTooltip describes the time left until a disappearing message
// is swept away: minutes for under an hour, hours for under a day,
// otherwise days, rounded up so a message never reads as having no
// time left while it is still here. A due or overdue timer, which the
// sweeper has not yet caught up with, reads as "any moment".
function expiryTooltip(expiresAt, nowMs) {
  const remaining = expiresAt - nowMs;
  if (remaining <= 0) {
    return 'Disappears any moment';
  }

  const minutes = Math.ceil(remaining / 60000);
  if (minutes < 60) {
    return `Disappears in ${minutes} ${plural(minutes, 'minute')}`;
  }

  const hours = Math.ceil(remaining / 3600000);
  if (hours < 24) {
    return `Disappears in ${hours} ${plural(hours, 'hour')}`;
  }

  const days = Math.ceil(remaining / 86400000);
  return `Disappears in ${days} ${plural(days, 'day')}`;
}

// plural suffixes unit with "s" unless n is exactly one.
function plural(n, unit) {
  return n === 1 ? unit : `${unit}s`;
}

// previewLine is the preview under a conversation's title. In groups it
// names who wrote the last message.
function previewLine(conv) {
  if (!conv.preview || conv.kind !== 'group') {
    return previewText(conv.preview);
  }

  if (conv.previewOutgoing) {
    return previewText(`You: ${conv.preview}`);
  }

  if (!conv.previewSender) {
    return previewText(conv.preview);
  }

  return previewText(`${conv.previewSender}: ${conv.preview}`);
}

// MAX_PREVIEW_LENGTH bounds a conversation row's one-line preview: a row
// shows a single elided line, so anything longer is laid out as rich
// text on the shell's UI thread for nothing.
var MAX_PREVIEW_LENGTH = 200;

// previewText cuts text to MAX_PREVIEW_LENGTH characters, for a
// conversation row's preview or search match, before it is escaped.
function previewText(text) {
  return String(text || '').slice(0, MAX_PREVIEW_LENGTH);
}

// MEDIA_LABELS are the texts the helper gives a photo, video, file,
// voice note, audio message or sticker sent without a caption, so lists
// and notifications have something to show.
var MEDIA_LABELS = { photo: '[Photo]', video: '[Video]', file: '[File]', voice: '[Voice message]', audio: '[Audio]', sticker: '[Sticker]' };

// caption is the text to show beside media: none when the text is only
// the label standing in for the media the bubble already shows.
function caption(text, media) {
  return media && MEDIA_LABELS[media.kind] === text ? '' : text;
}

// fileSize shows a size in bytes as a file manager would, or "" for none.
function fileSize(bytes) {
  if (!bytes) {
    return '';
  }

  const units = ['B', 'KB', 'MB', 'GB'];
  let size = bytes;
  let unit = 0;
  while (size >= 1024 && unit < units.length - 1) {
    size /= 1024;
    unit++;
  }

  return unit === 0 ? `${size} B` : `${size.toFixed(1)} ${units[unit]}`;
}

// baseName returns a file path's last segment, so a local path never
// shows in the composer's attachment chip.
function baseName(path) {
  return path.split('/').pop();
}

// savedLocationLabel names where media.save put a file, for the brief
// confirmation shown after Save: the full path with the user's home
// directory folded to "~", so it reads "Saved to ~/Downloads/clip.gif"
// rather than spelling out the whole path. This file is pure and never
// reads the environment itself, so home is whatever the caller's own
// $HOME resolved to; path is shown in full when it is not under home,
// or home is empty.
function savedLocationLabel(path, home) {
  const shown = home && path.startsWith(home + '/') ? '~' + path.slice(home.length) : path;
  return `Saved to ${shown}`;
}

// unreadLabel is the text an unread badge shows: the count itself, or
// "99+" once a wider number would start crowding whatever sits beside it.
function unreadLabel(count) {
  return count > 99 ? '99+' : String(count);
}

// duration shows a length in seconds as m:ss, or h:mm:ss, or "" for none.
function duration(seconds) {
  if (!seconds) {
    return '';
  }

  return formatClock(seconds);
}

// elapsed shows the same m:ss / h:mm:ss clock as duration, but always,
// even at zero: the voice note player's own position counts up from
// "0:00" rather than vanishing before playback starts, which duration's
// "unknown length" blank would do for an actual position of zero.
function elapsed(seconds) {
  return formatClock(Math.max(0, seconds || 0));
}

// formatClock is the m:ss / h:mm:ss text duration and elapsed share.
function formatClock(seconds) {
  const h = Math.floor(seconds / 3600);
  const m = Math.floor((seconds % 3600) / 60);
  const s = Math.floor(seconds % 60);

  return h > 0 ? `${h}:${pad(m)}:${pad(s)}` : `${m}:${pad(s)}`;
}

// photoSize shows a photo's pixel dimensions as "1920 × 1080", or "" when
// either dimension is not known yet.
function photoSize(width, height) {
  if (!width || !height) {
    return '';
  }

  return `${width} × ${height}`;
}

// MEDIA_FAILURE_REASONS are the safe category words the helper's
// media.fetch error can carry (see server/errors.go), each turned into a
// short phrase a person can actually read in a tooltip.
var MEDIA_FAILURE_REASONS = {
  'not-found': 'no longer available',
  expired: 'no longer on the phone',
  download: 'connection problem',
  decrypt: 'could not be verified',
  cache: 'storage problem',
  timeout: 'took too long',
  'too-large': 'too large to load automatically — tap to load'
};

// mediaFailureReason turns a media.fetch error's safe reason category
// into a short phrase for the "Unavailable" tooltip, or "" for an
// unrecognised or missing reason, so an older helper or a fetch that
// failed for some other tracked reason still shows plain "Unavailable".
function mediaFailureReason(reason) {
  return MEDIA_FAILURE_REASONS[reason] ?? '';
}

// MEDIA_KIND_NOUNS names the media a fetch failure happened for, in the
// phrasing "This <noun> ...", with "file" as the safe catch-all for a
// kind this map does not list.
var MEDIA_KIND_NOUNS = { photo: 'photo', video: 'video', voice: 'voice message', audio: 'audio message', sticker: 'sticker', file: 'file' };

// MEDIA_UNAVAILABLE_ENDINGS are the media.fetch reason categories that
// mean the file is truly gone, each as the sentence ending for
// mediaUnavailableMessage. Any other reason (a connection, cache or
// timeout problem) is worth retrying, so it keeps the helper's own
// generic error text instead of claiming the media is gone for good.
var MEDIA_UNAVAILABLE_ENDINGS = {
  'not-found': 'is no longer available.',
  expired: 'is no longer on the phone.',
  decrypt: 'could not be verified.'
};

// mediaUnavailableMessage names what could not be fetched, such as
// "This video is no longer available.", for a media.fetch reason that
// means the file is truly gone, or "" for any other reason, so the
// caller falls back to the helper's own generic error text instead.
function mediaUnavailableMessage(kind, reason) {
  const ending = MEDIA_UNAVAILABLE_ENDINGS[reason];
  if (!ending) {
    return '';
  }

  const noun = MEDIA_KIND_NOUNS[kind] ?? 'file';
  return `This ${noun} ${ending}`;
}
