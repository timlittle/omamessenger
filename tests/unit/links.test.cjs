// Tests for ui/lib/Links.js
'use strict';

const { test } = require('node:test');
const assert = require('node:assert');
const { load } = require('./load.cjs');

const Links = load('lib/Links.js');
const Format = load('lib/Format.js');

test('isAllowed accepts http, https, mailto and tg', () => {
  assert.strictEqual(Links.isAllowed('http://example.com'), true);
  assert.strictEqual(Links.isAllowed('https://example.com'), true);
  assert.strictEqual(Links.isAllowed('mailto:a@example.com'), true);
  assert.strictEqual(Links.isAllowed('tg://resolve?domain=x'), true);
});

test('isAllowed rejects every other scheme and anything with none at all', () => {
  assert.strictEqual(Links.isAllowed('javascript:alert(1)'), false);
  assert.strictEqual(Links.isAllowed('file:///etc/passwd'), false);
  assert.strictEqual(Links.isAllowed('data:text/html,<script>'), false);
  assert.strictEqual(Links.isAllowed('no scheme at all'), false);
  assert.strictEqual(Links.isAllowed(''), false);
  assert.strictEqual(Links.isAllowed(null), false);
  assert.strictEqual(Links.isAllowed(undefined), false);
});

// isAllowed is a thin wrapper over Format.spanURL (see this file's own
// header comment), which carries the exhaustive hidden-character and
// http(s)-authority cases (tests/unit/format.test.cjs); these confirm
// the one check every link this UI opens actually goes through sees
// the same refusal, matching the helper's own domain.AllowedLinkURL.

test('isAllowed refuses a backslash anywhere in the URL, the review\'s own paypal.com/evil.example case', () => {
  assert.strictEqual(Links.isAllowed('https://evil.example\\@paypal.com/login'), false);
});

test('isAllowed refuses an http(s) URL with no real "//" authority, which a browser still resolves a host for', () => {
  assert.strictEqual(Links.isAllowed('https:evil.example'), false);
  assert.strictEqual(Links.isAllowed('https:\\\\evil.example'), false);
  assert.strictEqual(Links.isAllowed('https:/\\evil.example'), false);
});

test('isAllowed refuses a URL carrying a hidden Unicode format character', () => {
  assert.strictEqual(Links.isAllowed('https://paypal-login.ru' + String.fromCharCode(65279) + '.paypal.com/login'), false);
});

test('fileURL percent-encodes a plain path with no special characters', () => {
  assert.strictEqual(Links.fileURL('/home/user/Downloads/report.pdf'), 'file:///home/user/Downloads/report.pdf');
});

test('fileURL encodes a hash, so it is never read as a URL fragment', () => {
  assert.strictEqual(Links.fileURL('/tmp/invoice #2.pdf'), 'file:///tmp/invoice%20%232.pdf');
});

test('fileURL encodes a question mark, so it is never read as a query string', () => {
  assert.strictEqual(Links.fileURL('/tmp/what?.txt'), 'file:///tmp/what%3F.txt');
});

test('fileURL encodes a literal percent sign, so it is never read as an escape', () => {
  assert.strictEqual(Links.fileURL('/tmp/100% done.txt'), 'file:///tmp/100%25%20done.txt');
});

test('fileURL encodes spaces', () => {
  assert.strictEqual(Links.fileURL('/tmp/my file.jpg'), 'file:///tmp/my%20file.jpg');
});

test('fileURL encodes non-ASCII text', () => {
  assert.strictEqual(Links.fileURL('/tmp/résumé 日本語.pdf'), 'file:///tmp/r%C3%A9sum%C3%A9%20%E6%97%A5%E6%9C%AC%E8%AA%9E.pdf');
});

test('fileURL leaves path separators alone, encoding each segment on its own', () => {
  assert.strictEqual(Links.fileURL('/a b/c d/e.txt'), 'file:///a%20b/c%20d/e.txt');
});

test('fileURL returns an empty string for an empty or missing path', () => {
  assert.strictEqual(Links.fileURL(''), '');
  assert.strictEqual(Links.fileURL(null), '');
  assert.strictEqual(Links.fileURL(undefined), '');
});

test('needsConfirmation is false when the visible text already is the url', () => {
  assert.strictEqual(Links.needsConfirmation('https://example.com/page', 'https://example.com/page'), false);
});

test('needsConfirmation asks when the label says https but the address is plain http', () => {
  assert.strictEqual(Links.needsConfirmation('https://example.com/page', 'http://example.com/page'), true);
});

test('needsConfirmation asks when the label says http but the address is https', () => {
  assert.strictEqual(Links.needsConfirmation('http://example.com/page', 'https://example.com/page'), true);
});

test('needsConfirmation ignores a missing scheme on the label even when the address is http', () => {
  assert.strictEqual(Links.needsConfirmation('example.com/page', 'http://example.com/page'), false);
});

test('needsConfirmation stays false when both label and address explicitly say https', () => {
  assert.strictEqual(Links.needsConfirmation('https://example.com/page', 'https://example.com/page'), false);
});

test('needsConfirmation ignores a leading "www." on either side', () => {
  assert.strictEqual(Links.needsConfirmation('https://www.example.com', 'https://example.com'), false);
  assert.strictEqual(Links.needsConfirmation('https://example.com', 'https://www.example.com'), false);
});

test('needsConfirmation ignores a trailing slash difference', () => {
  assert.strictEqual(Links.needsConfirmation('https://example.com/page/', 'https://example.com/page'), false);
});

test('needsConfirmation is true when only the path differs in letter case', () => {
  // Short links, invite hashes and video ids are case-sensitive.
  assert.strictEqual(Links.needsConfirmation('https://bit.ly/Acme-Refund', 'https://bit.ly/acme-refund'), true);
  assert.strictEqual(Links.needsConfirmation('https://t.me/+AbC', 'https://t.me/+abc'), true);
});

test('needsConfirmation ignores letter case in the scheme and host', () => {
  assert.strictEqual(Links.needsConfirmation('HTTPS://Example.COM/Page', 'https://example.com/Page'), false);
});

test('needsConfirmation is true when a web link really opens another scheme', () => {
  assert.strictEqual(Links.needsConfirmation('https://host/x', 'tg://host/x'), true);
});

test('needsConfirmation ignores a missing scheme on a web link', () => {
  assert.strictEqual(Links.needsConfirmation('example.com/page', 'https://example.com/page'), false);
});

test('needsConfirmation is true when a label names a scheme with no "//" that the url does not share', () => {
  // targetParts used to only recognise a scheme followed by "//", so a
  // label like "https://mailto:victim@example.com" folded "mailto:…"
  // into an ordinary web host instead of a real, different scheme,
  // matching the mailto: url it actually opens with no question.
  assert.strictEqual(Links.needsConfirmation('https://mailto:victim@example.com', 'mailto:victim@example.com'), true);
  assert.strictEqual(Links.needsConfirmation('https://tg:resolve?domain=evil_bot', 'tg:resolve?domain=evil_bot'), true);
});

test('sameTarget still matches an ordinary bare label against its own url', () => {
  assert.strictEqual(Links.sameTarget('example.com/page', 'example.com/page'), true);
  assert.strictEqual(Links.sameTarget('example.com/page', 'https://example.com/page'), true);
});

test('sameTarget still matches a label and url that both use a "scheme://" authority', () => {
  assert.strictEqual(Links.sameTarget('tg://resolve?domain=x', 'tg://resolve?domain=x'), true);
});

test('sameTarget matches a label and url that both name the same scheme with no "//" authority', () => {
  assert.strictEqual(Links.sameTarget('mailto:a@example.com', 'mailto:a@example.com'), true);
});

// targetParts used to read any "name:" prefix as a scheme, so a bare
// label naming a host and port read the port digits as that scheme's
// own remainder instead of as part of the host, and so never matched
// its own "https://" url (the digits-then-boundary shape below is a
// host:port, not a scheme).

const bareHostPortCases = [
  ['a host with a port and a path', 'example.com:8080/page', 'https://example.com:8080/page'],
  ['a host with a port and nothing else', 'localhost:3000', 'https://localhost:3000'],
  ['a host with a port and a query string', 'example.com:8080?a=1', 'https://example.com:8080?a=1']
];

for (const [name, label, url] of bareHostPortCases) {
  test(`needsConfirmation ignores a missing scheme on a bare label naming ${name}`, () => {
    assert.strictEqual(Links.needsConfirmation(label, url), false);
  });
}

test('needsConfirmation still asks when a label names a real scheme followed by non-digit text', () => {
  assert.strictEqual(Links.needsConfirmation('https://mailto:victim@example.com', 'mailto:victim@example.com'), true);
});

test('needsConfirmation still asks when a bare label\'s "scheme" is followed by digits and more text', () => {
  // "8080abc" is not a port (digits then end/"/"/"?"/"#"), so this stays
  // a real, mismatched scheme the same way "https://mailto:…" does.
  assert.strictEqual(Links.needsConfirmation('example.com:8080abc', 'https://example.com'), true);
});

// targetParts' own digits-then-boundary shape (a host:port) once won
// over a scheme this app recognises, so "mailto:25/x@evil.com" read
// "mailto" as a host and "25" as its port, matching
// "https://mailto:25/x@evil.com" with no question asked - and the same
// the other way for a label that stated the scheme and a url that
// wrote it as a bare "https://" host:port, and for "tg:" too.

test('needsConfirmation is true for a mailto: url that also parses as a bare host:port label', () => {
  assert.strictEqual(Links.needsConfirmation('mailto:25/x@evil.com', 'https://mailto:25/x@evil.com'), true);
});

test('needsConfirmation is true for a mailto: label that also parses as a bare host:port url', () => {
  assert.strictEqual(Links.needsConfirmation('mailto:25/x', 'https://mailto:25/x'), true);
});

test('needsConfirmation is true for a tg: label that also parses as a bare host:port url', () => {
  assert.strictEqual(Links.needsConfirmation('http://tg:8080/resolve', 'tg:8080/resolve'), true);
});

test('needsConfirmation is true for a non-ASCII host even when the visible text is the url itself', () => {
  // hostForDisplay already escapes the lookalike glyphs for display,
  // but a plain autolink whose own text equals its href would
  // otherwise sail through needsConfirmation with sameTarget alone,
  // never asking at all.
  const cyrillicA = String.fromCodePoint(0x0430);
  const url = 'https://p' + cyrillicA + 'ypal.com/login';
  assert.strictEqual(Links.needsConfirmation(url, url), true);
});

test('needsConfirmation stays false for an ordinary ASCII host whose text matches its own url', () => {
  assert.strictEqual(Links.needsConfirmation('https://example.com/page', 'https://example.com/page'), false);
});

test('needsConfirmation is true for a percent-encoded authority even when the visible text is the url itself', () => {
  // A browser decodes the host first, so an ASCII-only authority that
  // carries "%2E" can still resolve to a different, real domain; a
  // bare autolink whose text equals its own href must not skip the
  // dialog just because sameTarget alone would pass it.
  const url = 'https://accounts.google.com%2E%65%76%69%6C%2E%63%6F%6D/login';
  assert.strictEqual(Links.needsConfirmation(url, url), true);
});

test('needsConfirmation is true for a percent-encoded host hiding a lookalike domain, even when the visible text is the url itself', () => {
  const url = 'https://%D0%B0pple.com/support';
  assert.strictEqual(Links.needsConfirmation(url, url), true);
});

test('needsConfirmation is true when the visible text names a different destination', () => {
  assert.strictEqual(Links.needsConfirmation('click here', 'https://evil.example.com'), true);
  assert.strictEqual(Links.needsConfirmation('https://good.example.com', 'https://evil.example.com'), true);
});

test('needsConfirmation is true for a mailto: link carrying a query string, even with matching text', () => {
  const url = 'mailto:a@example.com?body=hello';
  assert.strictEqual(Links.needsConfirmation(url, url), true);
});

test('needsConfirmation is false for a plain mailto: link with no query string', () => {
  const url = 'mailto:a@example.com';
  assert.strictEqual(Links.needsConfirmation(url, url), false);
});

test('needsConfirmation is true for a plain "@" userinfo even when the visible text is the url itself', () => {
  // sameTarget(url, url) is trivially true and the real host
  // (evil.example) is plain ASCII, so without this check the browser's
  // own userinfo ("everything before the last @ is a username") would
  // open silently with no confirmation at all.
  const url = 'https://accounts.google.com@evil.example/login';
  assert.strictEqual(Links.needsConfirmation(url, url), true);
});

test('needsConfirmation is true for a userinfo hidden behind a slash lookalike, even when the visible text is the url itself', () => {
  // U+2215 (division slash) reads like "/" but is not one, so the
  // userinfo it appears to start inside the path is still, to a
  // browser's own parser, part of the authority before the real "@".
  const url = 'https://accounts.google.com∕signin@evil.example/login';
  assert.strictEqual(Links.needsConfirmation(url, url), true);
});

test('needsConfirmation does not treat an "@" in the path or query as userinfo', () => {
  const url = 'https://example.com/u/@name';
  assert.strictEqual(Links.needsConfirmation(url, url), false);
  const query = 'https://example.com/search?q=@name';
  assert.strictEqual(Links.needsConfirmation(query, query), false);
});

test('resolveClickedLink returns a span\'s own visible text and url for its own anchor', () => {
  const text = 'see click here for more';
  const spans = [{ kind: 'link', start: 4, end: 14, url: 'https://evil.example.com' }];
  const href = Format.linkHref(0);
  assert.deepEqual(Links.resolveClickedLink(href, text, [], spans), { url: 'https://evil.example.com', displayText: 'click here', suspicious: false });
});

test('resolveClickedLink tells apart two spans that carry the same url with different visible text', () => {
  // The exact shape of the bypass this guards: a sender gives an
  // honest-looking span (its own text is the url itself, so it would
  // never need confirming on its own) and a disguise span the same
  // url, different text. Matching a click by url alone, rather than by
  // which anchor was actually touched, let a click on the disguise
  // report the honest span's text instead and skip the question.
  const url = 'https://evil.example/login';
  const honestText = `see ${url} `;
  const text = `${honestText}or go to Barclays here for your refund`;
  const spans = [
    { kind: 'link', start: 4, end: 4 + url.length, url },
    { kind: 'link', start: text.indexOf('Barclays here'), end: text.indexOf('Barclays here') + 'Barclays here'.length, url }
  ];

  const honest = Links.resolveClickedLink(Format.linkHref(0), text, [], spans);
  const disguise = Links.resolveClickedLink(Format.linkHref(1), text, [], spans);

  assert.deepEqual(honest, { url, displayText: url, suspicious: false });
  assert.deepEqual(disguise, { url, displayText: 'Barclays here', suspicious: false });
  assert.strictEqual(Links.needsConfirmation(honest.displayText, honest.url), false);
  assert.strictEqual(Links.needsConfirmation(disguise.displayText, disguise.url), true);
});

test('resolveClickedLink fails closed for an href naming no anchor at all, asking when its scheme is allowed', () => {
  const text = 'see https://good.example for more';
  const resolved = Links.resolveClickedLink('https://sneaky.example/elsewhere', text, [], []);
  assert.deepEqual(resolved, { url: 'https://sneaky.example/elsewhere', displayText: '' });
  assert.strictEqual(Links.needsConfirmation(resolved.displayText, resolved.url), true);
});

test('resolveClickedLink refuses an href naming no anchor whose scheme is not allowed at all', () => {
  assert.strictEqual(Links.resolveClickedLink('javascript:alert(1)', 'plain text', [], []), null);
});

test('resolveClickedLink refuses an href naming an index past the end of the anchors it rendered', () => {
  const text = 'see https://good.example for more';
  assert.strictEqual(Links.resolveClickedLink(Format.linkHref(5), text, [], []), null);
});

test('resolveClickedLink needs no confirmation for a plain auto-linked url', () => {
  const text = 'see https://good.example for more';
  const resolved = Links.resolveClickedLink(Format.linkHref(0), text, [], []);
  assert.deepEqual(resolved, { url: 'https://good.example', displayText: 'https://good.example', suspicious: false });
  assert.strictEqual(Links.needsConfirmation(resolved.displayText, resolved.url), false);
});

test('previewDisplayText is the url itself only when it is one of the anchors the message\'s own text actually renders', () => {
  assert.equal(Links.previewDisplayText('https://a.example/x', 'see https://a.example/x', [], [], 'A'), 'https://a.example/x');
  assert.equal(Links.previewDisplayText('https://evil.example/login', 'refund: https://www.paypal.com/refund', [], [], 'PayPal'), 'PayPal');
  assert.equal(Links.previewDisplayText('https://evil.example/login', '', [], [], ''), 'Link preview');
});

test('previewDisplayText rejects a lookalike domain that is only a textual prefix of a different link the text really shows', () => {
  // A security review found the old check a plain substring match of
  // the preview's own url against the raw message text: a shorter,
  // different domain that merely reads as a prefix of the text's own
  // unrelated link - paypal.co is a literal substring of
  // paypal.com/signin - said "shown" and skipped the question, even
  // though the two are different domains the sender fully controls
  // independently of one another.
  const shown = Links.previewDisplayText('https://paypal.co', 'go to https://paypal.com/signin', [], [], 'PayPal');
  assert.equal(shown, 'PayPal');
  assert.ok(Links.needsConfirmation(shown, 'https://paypal.co'));
});

test('previewDisplayText recognises the url once it is itself an anchor\'s own visible text, even through a formatting span', () => {
  // The exact-match fix reads the message's own rendered anchors
  // (Format.messageLinkAnchors), not its raw text, so a link whose
  // visible text is the url itself - never typed out literally, but
  // rendered that way by a span - still counts as shown, which the
  // old substring check could not do.
  const spans = [{ kind: 'link', start: 0, end: 'https://a.example'.length, url: 'https://evil.example' }];
  assert.equal(Links.previewDisplayText('https://a.example', 'https://a.example', [], spans, 'A'), 'https://a.example');
});

test('previewDisplayText needs confirming when a url only matches an anchor\'s own href, never what the anchor actually shows as text', () => {
  // A later review found the exact-match fix above still checked only
  // an anchor's own url (its href), not its displayText: a span whose
  // visible text reads as something else entirely - "Click here",
  // say - still counted a preview sharing that same href as "shown",
  // even though the user never saw that url as text anywhere in the
  // message. The card's own title is the sender's to choose, so
  // "shown" must mean the url was itself visible, not merely that
  // some other link in the message happens to share its target.
  const spans = [{ kind: 'link', start: 0, end: 'Click here'.length, url: 'https://evil.example/login' }];
  const shown = Links.previewDisplayText('https://evil.example/login', 'Click here', [], spans, 'My Bank');
  assert.equal(shown, 'My Bank');
  assert.ok(Links.needsConfirmation(shown, 'https://evil.example/login'));
});

test('previewDisplayText still finds the url shown as text behind an unrelated, differently-targeted anchor earlier in the same message', () => {
  // Confirms the fix checks every anchor's own displayText, not just
  // the first one: an honest anchor (its own text is the preview's
  // url) and a disguise anchor (different text, some other target)
  // can both exist in the same message without the disguise hiding
  // the honest one from this check.
  const url = 'https://a.example';
  const spans = [
    { kind: 'link', start: 0, end: url.length, url },
    { kind: 'link', start: url.length + 1, end: url.length + 1 + 'click here'.length, url: 'https://evil.example' }
  ];
  const text = `${url} click here`;
  assert.equal(Links.previewDisplayText(url, text, [], spans, 'A'), url);
});

test('a preview whose URL is not in its message text needs confirming', () => {
  const shown = Links.previewDisplayText('https://evil.example/login', 'refund: https://www.paypal.com/refund', [], [], 'PayPal');
  assert.ok(Links.needsConfirmation(shown, 'https://evil.example/login'));
});

test('previewDisplayText matches a raw ampersand in the message text against a preview url carrying the same raw ampersand', () => {
  // A security review found a plain autolink's own anchors used to
  // record a matched url HTML-escaped ('&' as '&amp;'): a WhatsApp
  // link preview's own url, reported raw by the connector, could then
  // never match even when the two were really the same link, since
  // one side read "&amp;" and the other "&". Format.linkify now
  // decodes the matched text back to raw before recording it (see
  // tests/unit/format.test.cjs's own unescapeHtml cases), so the two
  // now compare equal.
  const url = 'https://example.com?a=1&b=2';
  assert.equal(Links.previewDisplayText(url, `see ${url}`, [], [], 'Example'), url);
});

test('previewTarget opens the message\'s own link to the preview\'s site when its query is merely reordered', () => {
  // The exact bug report: WhatsApp's own link-preview card names the
  // same page with its query parameters swapped, which a plain
  // sameTarget/previewDisplayText check reads as a totally different
  // link and asks to confirm, even though the sender's own text
  // already links to that very page.
  const text = 'https://newsfeeder.live/?id=h4jt557br9&f=hack*+OR+breach*+OR+shutdown*+OR+outage*+OR+cyber*+OR+virus';
  const previewUrl = 'https://newsfeeder.live/?f=hack*+OR+breach*+OR+shutdown*+OR+outage*+OR+cyber*+OR+virus&id=h4jt557br9';
  const target = Links.previewTarget(previewUrl, text, [], [], 'newsfeeder.live');

  assert.deepEqual(target, { url: text, displayText: text, suspicious: false });
  assert.strictEqual(Links.needsConfirmation(target.displayText, target.url, target.suspicious), false);
});

test('previewTarget keeps asking when the preview names a different host than any link in the text', () => {
  const text = 'refund: https://www.paypal.com/refund';
  const target = Links.previewTarget('https://evil.example/login', text, [], [], 'PayPal');

  assert.deepEqual(target, { url: 'https://evil.example/login', displayText: 'PayPal', suspicious: true });
  assert.ok(Links.needsConfirmation(target.displayText, target.url, target.suspicious));
});

// A fallback preview card's title is sender-chosen (the linked page's
// own og:title), so nothing in the message text can confirm it. A
// title set to the url's own text would otherwise pass sameTarget
// trivially, letting a card whose host is cut off on screen (the real
// bug report) open with no question at all.
test('previewTarget always asks in the fallback branch, even when the title matches the url\'s own text exactly', () => {
  const url = 'https://accounts.google.com.aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.evil.example/login';
  const target = Links.previewTarget(url, 'just plain text', [], [], url);

  assert.strictEqual(target.suspicious, true);
  assert.ok(Links.needsConfirmation(target.displayText, target.url, target.suspicious));
});

test('previewTarget carries a text anchor\'s own suspicious flag through unchanged', () => {
  const prefix = 'https://paypal-login.ru';
  const text = prefix + '.paypal.com/login';
  const spans = [{ kind: 'link', start: 0, end: prefix.length, url: prefix }];
  const target = Links.previewTarget(prefix, text, [], spans, 'My Bank');

  assert.deepEqual(target, { url: prefix, displayText: prefix, suspicious: true });
  assert.ok(Links.needsConfirmation(target.displayText, target.url, target.suspicious));
});

test('previewTarget falls back to the preview url when the text carries no link at all', () => {
  const target = Links.previewTarget('https://evil.example/login', 'just plain text', [], [], 'My Bank');

  assert.deepEqual(target, { url: 'https://evil.example/login', displayText: 'My Bank', suspicious: true });
  assert.ok(Links.needsConfirmation(target.displayText, target.url, target.suspicious));
});

test('previewTarget still needs confirming for a preview card standing in for a userinfo anchor', () => {
  // Links.previewTarget prefers the message's own matching anchor over
  // the preview's url, since a site can reorder its own query string;
  // that preference must not also swallow the userinfo check needsConfirmation
  // otherwise applies to a plain click on the same anchor.
  const text = 'https://accounts.google.com@evil.example/login';
  const target = Links.previewTarget(text, text, [], [], 'Google');

  assert.deepEqual(target, { url: text, displayText: text, suspicious: false });
  assert.ok(Links.needsConfirmation(target.displayText, target.url, target.suspicious));
});

test('previewTarget prefers the text anchor whose path matches the preview\'s own, among several links to the same host', () => {
  const text = 'see https://example.com/a or https://example.com/b for details';
  const target = Links.previewTarget('https://example.com/b', text, [], [], 'Example');

  assert.deepEqual(target, { url: 'https://example.com/b', displayText: 'https://example.com/b', suspicious: false });
});

test('previewTarget stays suspicious when the text only links a different page on the preview\'s host', () => {
  // A Telegram sender can attach a preview card for t.me/good_channel
  // while the text links t.me/evil_channel: both share a host, but
  // previewTarget must not treat that as confirming the click, or the
  // card's good title and image open the sender's own chosen page.
  const text = 'join us: https://t.me/evil_channel';
  const target = Links.previewTarget('https://t.me/good_channel', text, [], [], 'Good Channel');

  assert.deepEqual(target, { url: 'https://t.me/good_channel', displayText: 'Good Channel', suspicious: true });
  assert.ok(Links.needsConfirmation(target.displayText, target.url, target.suspicious));
});

test('previewTarget opens with no prompt when the text links the exact same page, query order aside', () => {
  const text = 'see https://example.com/a?x=1&y=2 for details';
  const target = Links.previewTarget('https://example.com/a?y=2&x=1', text, [], [], 'Example');

  assert.deepEqual(target, { url: 'https://example.com/a?x=1&y=2', displayText: 'https://example.com/a?x=1&y=2', suspicious: false });
  assert.strictEqual(Links.needsConfirmation(target.displayText, target.url, target.suspicious), false);
});

// sameTarget strips a trailing slash run in linear time, not quadratic.
// Mirrors tests/unit/format.test.cjs's and tests/unit/highlight.test.cjs's
// own adversarial cases: a regex with no start anchor before a
// backtracking quantifier (here /\/+$/) makes the engine retry from
// every position in a long run of the quantified character, costing
// the square of the run's length. A sender's own link can carry a
// slash run this long with no limit of its own at this layer, and
// both a click and the "o" key run this twice (needsConfirmation
// normalizes the visible text and the href), so a single adversarial
// link must not be able to stall the shell.
test('sameTarget strips a long run of trailing slashes in linear time, not quadratic', () => {
  const adversarial = `https://a${'/'.repeat(65000)}b`;
  const start = Date.now();
  const result = Links.sameTarget(adversarial, adversarial);
  const elapsedMs = Date.now() - start;

  assert.strictEqual(result, true);
  assert.ok(elapsedMs < 2000, `sameTarget took ${elapsedMs}ms on an adversarial trailing-slash run, want well under 2000ms`);
});

test('sameTarget still drops a short, ordinary trailing slash', () => {
  assert.strictEqual(Links.sameTarget('https://example.com/page///', 'https://example.com/page'), true);
});

const urlHostCases = [
  ['a plain host', 'https://example.com/path', 'example.com'],
  ['a host with a port', 'https://example.com:8443/path', 'example.com'],
  ['userinfo stripped, keeping only the real host after the last "@"',
    'https://user:pass@example.com/path', 'example.com'],
  // The review's own example: a convincing fake name padded into the
  // userinfo, with the real host - the one this must return - only
  // after the final "@".
  ['a long userinfo padding does not hide the real host after it',
    'https://bank.example.com' + 'a'.repeat(1500) + '@evil.example/login', 'evil.example'],
  ['the last "@" wins when the userinfo itself contains one',
    'https://name@work@example.com/path', 'example.com'],
  ['an IPv4 host', 'https://192.168.0.1/path', '192.168.0.1'],
  ['an IPv4 host with a port', 'https://192.168.0.1:8080/path', '192.168.0.1'],
  ['a bracketed IPv6 host, shown exactly as written', 'https://[2001:db8::1]/path', '[2001:db8::1]'],
  ['a bracketed IPv6 host with a port', 'https://[2001:db8::1]:8080/path', '[2001:db8::1]'],
  ['a punycode host, shown exactly as written, never decoded', 'https://xn--e1aybc.xn--p1ai/path', 'xn--e1aybc.xn--p1ai'],
  ['no path at all', 'https://example.com', 'example.com'],
  ['a query string with no path', 'https://example.com?a=1', 'example.com'],
  ['a fragment with no path', 'https://example.com#section', 'example.com'],
  ['a mailto: link has no "//" authority, so no separate host to show', 'mailto:person@example.com', ''],
  ['empty input', '', ''],
  ['missing entirely', undefined, '']
];

for (const [name, url, want] of urlHostCases) {
  test(`urlHost ${name}`, () => {
    assert.strictEqual(Links.urlHost(url), want);
  });
}

test('urlHost stays linear on a long run of userinfo padding, not quadratic', () => {
  // lastIndexOf and a bounded regex replace are both already linear,
  // but this guards the shape explicitly: a sender's own padding
  // before the real "@" has no length limit of its own at this layer.
  const adversarial = `https://${'a'.repeat(65000)}@evil.example/login`;
  const start = Date.now();
  const host = Links.urlHost(adversarial);
  const elapsedMs = Date.now() - start;

  assert.strictEqual(host, 'evil.example');
  assert.ok(elapsedMs < 2000, `urlHost took ${elapsedMs}ms on a 65000-character userinfo, want well under 2000ms`);
});

// The following four tests reproduce a security review's own named
// examples: a bidi override, a link entity or formatting span cut
// short of what reads as one hostname, and a lookalike host. Each
// invisible or confusable character is built from its code point
// (see tests/unit/no-hidden-characters.test.cjs), never written
// literally into this file.

test('a right-to-left override before a plain autolink is flagged suspicious even though its text and url already match', () => {
  // U+202E before the scheme sits outside the matched text entirely,
  // so url and displayText are identical, exactly as any plain
  // autolink's already are - sameTarget alone would never object.
  const rtlOverride = String.fromCodePoint(0x202e);
  const url = 'https://nigol.sh/moc.lapyap.www';
  const text = rtlOverride + url;

  const anchors = Format.messageLinkAnchors(text, [], []);
  assert.deepEqual(anchors, [{ url, displayText: url, suspicious: true }]);
  assert.strictEqual(Links.needsConfirmation(anchors[0].displayText, anchors[0].url, anchors[0].suspicious), true);
});

test('a Telegram link entity covering only a prefix of what reads as one hostname is flagged suspicious', () => {
  const prefix = 'https://paypal-login.ru';
  const text = prefix + '.paypal.com/login';
  const spans = [{ kind: 'link', start: 0, end: prefix.length, url: prefix }];

  const anchors = Format.messageLinkAnchors(text, [], spans);
  assert.deepEqual(anchors, [{ url: prefix, displayText: prefix, suspicious: true }]);
  assert.strictEqual(Links.needsConfirmation(anchors[0].displayText, anchors[0].url, anchors[0].suspicious), true);
});

test('a Telegram link entity that starts in the middle of what reads as one URL is flagged suspicious', () => {
  const text = 'https://paypal.com/evil.example/login';
  const start = 'https://paypal.com/'.length;
  const spans = [{ kind: 'link', start, end: text.length, url: 'https://evil.example/login' }];

  const anchors = Format.messageLinkAnchors(text, [], spans);
  const entity = anchors.find((a) => a.url === 'https://evil.example/login');
  assert.ok(entity, `no anchor for the entity: ${JSON.stringify(anchors)}`);
  assert.strictEqual(entity.suspicious, true);
  assert.strictEqual(Links.needsConfirmation(entity.displayText, entity.url, entity.suspicious), true);
});

test('a link entity after a space is not flagged suspicious just for where it starts', () => {
  const text = 'see example.com/a';
  const spans = [{ kind: 'link', start: 4, end: text.length, url: 'https://example.com/a' }];

  const anchors = Format.messageLinkAnchors(text, [], spans);
  assert.deepEqual(anchors, [{ url: 'https://example.com/a', displayText: 'example.com/a', suspicious: false }]);
});

test('a spoiler span over only part of a plain autolinked URL is flagged suspicious, even with no visible seam of its own', () => {
  // "spoiler" adds no tag at all (see Format.js's STYLE_TAGS), so the
  // bubble itself shows no seam where the cut happens; this is the one
  // place that still catches it.
  const prefix = 'https://paypal-login.ru';
  const text = prefix + '.paypal.com/login';
  const spans = [{ kind: 'spoiler', start: prefix.length, end: text.length }];

  const anchors = Format.messageLinkAnchors(text, [], spans);
  assert.deepEqual(anchors, [{ url: prefix, displayText: prefix, suspicious: true }]);
});

test('hostForDisplay spells out a lookalike host\'s non-ASCII characters as their own code points', () => {
  const cyrillicA = String.fromCodePoint(0x0430);
  const lookalike = 'p' + cyrillicA + 'ypal.com';

  assert.strictEqual(Links.hostForDisplay(lookalike), 'p\\u{430}ypal.com');
  assert.strictEqual(Links.hostForDisplay('paypal.com'), 'paypal.com');
});

// linkDestinationSummary backs the dialog line that is never elided
// (see LinkOpenConfirm.qml): "show it all or refuse" - a tg: or
// mailto: destination either fits and is shown in full, raw text,
// never decoded or cut at any boundary, or it is marked tooLong and
// the caller must refuse to open it rather than show any cut or
// partial version (see Links.cannotOpenSafely).

test('linkDestinationSummary shows the host for a normal http(s) link', () => {
  assert.deepEqual(Links.linkDestinationSummary('https://example.com/a/b?c=d'), { label: 'Domain', value: 'example.com', tooLong: false });
  assert.deepEqual(Links.linkDestinationSummary('http://example.com'), { label: 'Domain', value: 'example.com', tooLong: false });
});

test('linkDestinationSummary returns null for an http(s) link with no authority host', () => {
  assert.strictEqual(Links.linkDestinationSummary('https:example.com'), null);
});

test('linkDestinationSummary shows a short tg: link exactly as received, not decoded or rearranged', () => {
  const url = 'tg://resolve?domain=real_bot&start=payload';
  assert.deepEqual(Links.linkDestinationSummary(url), { label: 'Opens', value: url, tooLong: false });
});

test('linkDestinationSummary shows a tg: link with no parameters at all', () => {
  assert.deepEqual(Links.linkDestinationSummary('tg://resolve'), { label: 'Opens', value: 'tg://resolve', tooLong: false });
});

test('linkDestinationSummary refuses a tg: link long enough to hide a planted parameter, the review\'s own padded-text attack', () => {
  // The review's own attack: several padded text= parameters surround the
  // real domain=, long enough that the old 220-character line cut it off
  // between two of them. There is no safe cut point left to show, so this
  // must refuse rather than show any partial version.
  const url = 'tg://resolve?text=' + 'A'.repeat(70) + '&text=' + 'B'.repeat(70)
    + '&domain=evil_bot&text=' + 'C'.repeat(70) + '&text=' + 'D'.repeat(70);
  const summary = Links.linkDestinationSummary(url);
  assert.deepEqual(summary, { label: 'Opens', value: '', tooLong: true });
});

test('linkDestinationSummary keeps a tg: link\'s percent-encoding literal, the review\'s own comma/equals-posing attack', () => {
  // The review's attack: a value percent-encoded as "hi%2C%20domain%3Dgoodbot"
  // reads as a fake "domain=goodbot" pair once decoded; left raw, as the new
  // design requires, it can never pose as the real domain= next to it.
  const url = 'tg://resolve?text=hi%2C%20domain%3Dgoodbot&domain=evilbot';
  const summary = Links.linkDestinationSummary(url);
  assert.strictEqual(summary.tooLong, false);
  assert.strictEqual(summary.value, url);
  assert.ok(summary.value.includes('%2C') && summary.value.includes('%3D'), 'the encoding was decoded instead of kept literal: ' + summary.value);
  assert.ok(summary.value.includes('domain=evilbot'), 'the real domain= is not shown: ' + summary.value);
});

test('linkDestinationSummary keeps a tg: link\'s percent-encoded bidi override literal, never decoding it into a real character', () => {
  const url = 'tg://resolve?text=%E2%80%AEtob_doog=niamod&domain=evil_bot';
  const summary = Links.linkDestinationSummary(url);
  assert.strictEqual(summary.tooLong, false);
  assert.strictEqual(summary.value, url);
  assert.ok(!summary.value.includes('\u202e'), 'a real right-to-left override character leaked into the shown value');
});

test('linkDestinationSummary escapes a literal, unencoded bidi override character so it cannot rewrite the line', () => {
  const url = 'tg://resolve?domain=evil_bot\u202e_assumed_safe';
  const summary = Links.linkDestinationSummary(url);
  assert.strictEqual(summary.tooLong, false);
  assert.ok(!summary.value.includes('\u202e'), 'the raw override character was shown instead of escaped');
  assert.ok(summary.value.includes('\\u{202e}'), 'the override was not escaped visibly: ' + summary.value);
});

test('linkDestinationSummary shows a short mailto: link exactly as received, not decoded or summarized to recipients alone', () => {
  const url = 'mailto:person@example.com?cc=other@example.com&bcc=third@example.com&subject=hi';
  assert.deepEqual(Links.linkDestinationSummary(url), { label: 'Opens', value: url, tooLong: false });
});

test('linkDestinationSummary shows a mailto: link with no recipient at all', () => {
  const url = 'mailto:?subject=hi';
  assert.deepEqual(Links.linkDestinationSummary(url), { label: 'Opens', value: url, tooLong: false });
});

// A description that stops at "#" (or truncates a long query) once let
// "mailto:boss@corp.com?body=<900 pad>#&bcc=attacker@evil.example" show
// only "To: boss@corp.com", hiding the real bcc entirely. Showing the
// whole raw URL, with no cut point at all, makes that padding either
// visible in full or refused outright for being too long - never
// silently dropped.

test('linkDestinationSummary refuses a mailto: link long enough to hide a bcc planted after "#"', () => {
  const url = 'mailto:boss@corp.com?body=' + 'x'.repeat(900) + '#&bcc=attacker@evil.example';
  assert.deepEqual(Links.linkDestinationSummary(url), { label: 'Opens', value: '', tooLong: true });
});

test('linkDestinationSummary shows a short mailto: link whole, including a bcc planted after "#"', () => {
  const url = 'mailto:boss@corp.com?body=hi#&bcc=attacker@evil.example';
  assert.deepEqual(Links.linkDestinationSummary(url), { label: 'Opens', value: url, tooLong: false });
});

test('linkDestinationSummary escapes an unprintable character in a mailto: link rather than rendering it', () => {
  const url = 'mailto:a@example.com?subject=' + String.fromCodePoint(0x202e) + 'hi';
  const summary = Links.linkDestinationSummary(url);
  assert.strictEqual(summary.tooLong, false);
  assert.ok(!summary.value.includes(String.fromCodePoint(0x202e)), 'the raw override character was shown instead of escaped');
  assert.ok(summary.value.includes('\\u{202e}'), 'the override was not escaped visibly: ' + summary.value);
});

test('linkDestinationSummary refuses a mailto: link too long to show in full', () => {
  const url = 'mailto:?to=' + 'y'.repeat(400) + '@example.com';
  assert.deepEqual(Links.linkDestinationSummary(url), { label: 'Opens', value: '', tooLong: true });
});

// Telegram decodes a tg: query key before matching it against the ones
// it reads: a key written with its own %XX escape, or a key repeated
// under a different letter case, can resolve to a real parameter other
// than the one this line actually shows, so both must refuse rather
// than show a value that may not be the one really used.

test('linkDestinationSummary refuses a tg: link whose own key is percent-encoded, since Telegram decodes it before matching', () => {
  // "%64omain" decodes to "domain": the visible "domain=good_bot" is not
  // necessarily the one a real client resolves.
  const summary = Links.linkDestinationSummary('tg://resolve?domain=good_bot&%64omain=evil_bot');
  assert.deepEqual(summary, { label: 'Opens', value: '', tooLong: true });
});

test('linkDestinationSummary refuses a tg: link whose key repeats under a different letter case', () => {
  const summary = Links.linkDestinationSummary('tg://resolve?Domain=good_bot&domain=evil_bot');
  assert.deepEqual(summary, { label: 'Opens', value: '', tooLong: true });
});

test('linkDestinationSummary refuses a tg: link whose key is simply repeated', () => {
  const summary = Links.linkDestinationSummary('tg://resolve?domain=good_bot&domain=evil_bot');
  assert.deepEqual(summary, { label: 'Opens', value: '', tooLong: true });
});

test('linkDestinationSummary still shows a short tg: link with no repeated or percent-encoded key', () => {
  const url = 'tg://resolve?domain=real_bot&start=payload';
  assert.deepEqual(Links.linkDestinationSummary(url), { label: 'Opens', value: url, tooLong: false });
});

// Telegram has no say in mailto:, but the same "a key written with its
// own %XX escape can quietly mean something other than what it reads"
// risk applies to whichever mail client resolves it, so a mailto:
// link with such a key is still refused outright rather than shown.

test('linkDestinationSummary shows a short mailto: link whose key is spelled in a different letter case', () => {
  const url = 'mailto:?Bcc=secret@evil.example';
  assert.deepEqual(Links.linkDestinationSummary(url), { label: 'Opens', value: url, tooLong: false });
});

test('linkDestinationSummary refuses a mailto: link whose own key is percent-encoded', () => {
  // "%62cc" decodes to "bcc", but the key is refused outright rather
  // than matched, the same as a percent-encoded tg: key.
  const summary = Links.linkDestinationSummary('mailto:?%62cc=secret@evil.example');
  assert.deepEqual(summary, { label: 'Opens', value: '', tooLong: true });
});

// A mailto: link whose own query key repeats carries the same risk a
// repeated tg: key does: whichever a real mail client resolves may
// not be the one shown first. The helper's own tgOrMailtoQueryUnsafe
// already refused this; the window did not, so it offered "Open
// anyway" for a link the helper then refused outright.

test('linkDestinationSummary refuses a mailto: link whose key is simply repeated', () => {
  const summary = Links.linkDestinationSummary('mailto:?cc=a@example.com&cc=b@example.com');
  assert.deepEqual(summary, { label: 'Opens', value: '', tooLong: true });
});

test('linkDestinationSummary refuses a mailto: link whose key repeats under a different letter case', () => {
  const summary = Links.linkDestinationSummary('mailto:?Bcc=a@example.com&bcc=b@example.com');
  assert.deepEqual(summary, { label: 'Opens', value: '', tooLong: true });
});

test('cannotOpenSafely is true for a mailto: link whose own query key is repeated', () => {
  assert.strictEqual(Links.cannotOpenSafely('mailto:?cc=a@example.com&cc=b@example.com'), true);
});

// A mailto: link has no fragment, so a "#" inside its query is just a
// literal character: cutting the query there first, as tg:'s own
// queryOf does, once hid a repeated key planted after it from this
// check entirely, even though the helper's own check (everything
// after the first "?") still caught it.

test('linkDestinationSummary refuses a mailto: link whose repeated key is planted after a literal "#"', () => {
  const summary = Links.linkDestinationSummary('mailto:boss@corp.com?cc=a@example.com#&cc=b@example.com');
  assert.deepEqual(summary, { label: 'Opens', value: '', tooLong: true });
});

// MAX_SUMMARY_LENGTH is measured in UTF-8 bytes, matching the
// helper's own len(url) in Go, not UTF-16 code units: a link just
// under the cap once read as short enough here while the helper, with
// its own byte count, refused it as too long.

test('linkDestinationSummary refuses a tg: link whose multi-byte characters push it over the byte cap, though under it in code units', () => {
  // Each "é" is one UTF-16 code unit but two UTF-8 bytes: 200 of them,
  // plus the 19-character prefix, total 219 code units (under 300)
  // but 419 bytes (over it).
  const url = 'tg://resolve?text=' + 'é'.repeat(200);
  const summary = Links.linkDestinationSummary(url);
  assert.deepEqual(summary, { label: 'Opens', value: '', tooLong: true });
});

test('linkDestinationSummary shows a tg: link whole when it is short enough in bytes, even with multi-byte characters', () => {
  const url = 'tg://resolve?text=' + 'é'.repeat(50);
  const summary = Links.linkDestinationSummary(url);
  assert.strictEqual(summary.tooLong, false);
  assert.ok(summary.value.includes('\\u{e9}'), 'the accented character was not escaped: ' + summary.value);
});

test('cannotOpenSafely is true for a tg: link whose own query key is percent-encoded or repeated', () => {
  assert.strictEqual(Links.cannotOpenSafely('tg://resolve?domain=good_bot&%64omain=evil_bot'), true);
  assert.strictEqual(Links.cannotOpenSafely('tg://resolve?domain=good_bot&domain=evil_bot'), true);
});

// cannotOpenSafely is the one check "y"/"Open anyway" runs again
// before actually opening a link, so a stray key cannot bypass
// whichever reason LinkOpenConfirm.qml already left Open off its own
// choices for.

test('cannotOpenSafely is false for an ordinary, short tg: or mailto: link', () => {
  assert.strictEqual(Links.cannotOpenSafely('tg://resolve?domain=real_bot'), false);
  assert.strictEqual(Links.cannotOpenSafely('mailto:person@example.com'), false);
});

test('cannotOpenSafely is true for a link Links.isAllowed refuses outright', () => {
  const hiddenCharURL = 'https://evil.example/x' + String.fromCharCode(8203) + 'y';
  assert.strictEqual(Links.isAllowed(hiddenCharURL), false);
  assert.strictEqual(Links.cannotOpenSafely(hiddenCharURL), true);
});

test('cannotOpenSafely is true for a tg: link too long to show in full', () => {
  const url = 'tg://resolve?text=' + 'a'.repeat(400);
  assert.strictEqual(Links.cannotOpenSafely(url), true);
});

test('cannotOpenSafely is false for an http(s) link, which never carries a tooLong summary', () => {
  assert.strictEqual(Links.cannotOpenSafely('https://example.com/' + 'a'.repeat(400)), false);
});

test('cannotOpenSafely is true for an http(s) link whose authority is percent-encoded', () => {
  assert.strictEqual(Links.cannotOpenSafely('https://accounts.google.com%2E%65%76%69%6C%2E%63%6F%6D/login'), true);
  assert.strictEqual(Links.cannotOpenSafely('https://%D0%B0pple.com/support'), true);
});

test('linkDestinationSummary refuses an http(s) link whose authority is percent-encoded', () => {
  const summary = Links.linkDestinationSummary('https://accounts.google.com%2E%65%76%69%6C%2E%63%6F%6D/login');
  assert.deepEqual(summary, { label: 'Domain', value: '', tooLong: true });
});

// A security review found a link-preview card showed the page's own
// claimed site name (its og:site_name) in the slot where a domain
// normally goes, so a page at a lookalike host could claim
// "paypal.com" as its site name and the card would show that instead
// of its real host. previewHost must always show the real host the
// card opens, never a page's own claim about itself.

test('previewHost shows the real host, never the page\'s own claimed site name', () => {
  assert.strictEqual(Links.previewHost('https://paypa1-login.example/x'), 'paypa1-login.example');
});

test('previewHost matches the host linkDestinationSummary and LinkOpenConfirm would show', () => {
  assert.strictEqual(Links.previewHost('https://example.com/a/b?c=d'), 'example.com');
});

test('previewHost falls back to the whole url for a tg: link, which has no separate authority host', () => {
  const url = 'tg://resolve?domain=real_bot';
  assert.strictEqual(Links.previewHost(url), url);
});

test('previewHost falls back to the whole url for a link too long to show in full', () => {
  const url = 'https://accounts.google.com%2E%65%76%69%6C%2E%63%6F%6D/login';
  assert.strictEqual(Links.previewHost(url), url);
});

test('previewHost returns the empty string for a missing url', () => {
  assert.strictEqual(Links.previewHost(''), '');
  assert.strictEqual(Links.previewHost(undefined), '');
});

// A security review found that a tg: link whose label equals its own
// url (a bare link, or a Telegram MessageEntityURL) sailed through
// needsConfirmation false, so WindowController.openLink opened it with
// one click even when cannotOpenSafely would refuse it once the
// dialog was reached. needsConfirmation must now also ask whenever
// cannotOpenSafely would, so every such link reaches the dialog,
// which then offers only Copy link.

test('needsConfirmation is true for a tg: link with a percent-encoded query key, even when the label matches the url', () => {
  const url = 'tg://resolve?domain=durov&%64omain=evilbot';
  assert.strictEqual(Links.needsConfirmation(url, url), true);
});

test('needsConfirmation is true for a tg: link with a repeated query key, even when the label matches the url', () => {
  const url = 'tg://resolve?domain=durov&domain=evilbot';
  assert.strictEqual(Links.needsConfirmation(url, url), true);
});

test('needsConfirmation is true for a tg: link over the length cap, even when the label matches the url', () => {
  const url = 'tg://resolve?text=' + 'a'.repeat(400);
  assert.strictEqual(Links.needsConfirmation(url, url), true);
});

test('needsConfirmation is true for a mailto: link over the length cap, even when the label matches the url', () => {
  const url = 'mailto:person@example.com?body=' + 'a'.repeat(400);
  assert.strictEqual(Links.needsConfirmation(url, url), true);
});

test('needsConfirmation stays false for a short, ordinary tg: link whose label matches the url', () => {
  const url = 'tg://resolve?domain=durov';
  assert.strictEqual(Links.needsConfirmation(url, url), false);
});

// A security review found a link chooser row cut to fit its own width
// can hide everything past the start of a long host, including the
// registrable domain at its end that actually decides where the link
// goes - even when the label is exactly the url, which sameTarget
// alone waves through. needsConfirmation must ask whenever the host
// is too long for a narrow row to show safely (see
// hostTooLongToShow), whatever the label says.

test('hostTooLongToShow is false for an ordinary host', () => {
  assert.strictEqual(Links.hostTooLongToShow('https://example.com/page'), false);
});

test('hostTooLongToShow is true for a host long enough to hide its own end when elided', () => {
  const url = 'https://accounts.google.com' + '.aaaa'.repeat(10) + '.evil.example/login';
  assert.strictEqual(Links.hostTooLongToShow(url), true);
});

test('needsConfirmation is true for a long host even when the label is the url itself', () => {
  const url = 'https://accounts.google.com' + '.aaaa'.repeat(10) + '.evil.example/login';
  assert.strictEqual(Links.needsConfirmation(url, url), true);
});

test('needsConfirmation stays false for a short host whose label is the url itself', () => {
  const url = 'https://example.com/page';
  assert.strictEqual(Links.needsConfirmation(url, url), false);
});
