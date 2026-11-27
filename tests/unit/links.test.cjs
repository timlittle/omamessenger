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
// (see LinkOpenConfirm.qml): it must always stay short even when the
// URL itself is sender-controlled and arbitrarily long.

test('linkDestinationSummary shows the host for a normal http(s) link', () => {
  assert.deepEqual(Links.linkDestinationSummary('https://example.com/a/b?c=d'), { label: 'Domain', value: 'example.com' });
  assert.deepEqual(Links.linkDestinationSummary('http://example.com'), { label: 'Domain', value: 'example.com' });
});

test('linkDestinationSummary returns null for an http(s) link with no authority host', () => {
  assert.strictEqual(Links.linkDestinationSummary('https:example.com'), null);
});

test('linkDestinationSummary shows a tg: link\'s path and destination-picking parameters, the review\'s own resolve attack', () => {
  // The review's attack: tg://resolve?x=<1500 a's>&domain=attacker_bot&start=payload.
  // The old "Domain: resolve" line left domain= cut off by the description's 8-line elide.
  const padding = 'a'.repeat(1500);
  const summary = Links.linkDestinationSummary('tg://resolve?x=' + padding + '&domain=attacker_bot&start=payload');
  assert.strictEqual(summary.label, 'Opens');
  assert.ok(summary.value.includes('resolve'), 'value does not name the path: ' + summary.value);
  assert.ok(summary.value.includes('domain=attacker_bot'), 'value drops domain=: ' + summary.value);
  assert.ok(summary.value.includes('start=payload'), 'value drops start=: ' + summary.value);
  assert.ok(!summary.value.includes(padding), 'value still carries the unrelated padding');
  assert.ok(summary.value.length < 300, 'value is not bounded: ' + summary.value.length);
});

test('linkDestinationSummary shows a mailto: link\'s recipients, the review\'s own hidden-to attack', () => {
  // The review's attack: mailto:?body=<pad>&to=attacker@example.com, which hid
  // the recipient entirely behind the description's elide.
  const padding = 'b'.repeat(1500);
  const summary = Links.linkDestinationSummary('mailto:?body=' + padding + '&to=attacker@example.com');
  assert.deepEqual(summary, { label: 'To', value: 'attacker@example.com' });
});

test('linkDestinationSummary shows a mailto: link\'s own path address plus any to/cc/bcc', () => {
  assert.deepEqual(Links.linkDestinationSummary('mailto:person@example.com'), { label: 'To', value: 'person@example.com' });
  assert.deepEqual(
    Links.linkDestinationSummary('mailto:person@example.com?cc=other@example.com&bcc=third@example.com&subject=hi'),
    { label: 'To', value: 'person@example.com, other@example.com, third@example.com' }
  );
});

test('linkDestinationSummary returns null for a mailto: link with no recipient at all', () => {
  assert.strictEqual(Links.linkDestinationSummary('mailto:?subject=hi'), null);
});

test('linkDestinationSummary shows a tg: link with no parameters at all', () => {
  assert.deepEqual(Links.linkDestinationSummary('tg://resolve'), { label: 'Opens', value: 'resolve' });
});

test('linkDestinationSummary truncates a single destination parameter\'s value instead of dropping the whole line', () => {
  const summary = Links.linkDestinationSummary('tg://resolve?domain=' + 'c'.repeat(500));
  assert.strictEqual(summary.label, 'Opens');
  assert.ok(summary.value.startsWith('resolve, domain=ccccc'));
  assert.ok(summary.value.length < 200, 'truncated value is still unbounded: ' + summary.value.length);
});

test('linkDestinationSummary stays bounded even with many repeated or duplicated destination parameters', () => {
  const many = Array.from({ length: 50 }, (_, i) => 'domain=bot' + i).join('&');
  const summary = Links.linkDestinationSummary('tg://resolve?' + many);
  assert.strictEqual(summary.label, 'Opens');
  assert.ok(summary.value.length < 300, 'value is not bounded against many duplicate params: ' + summary.value.length);
});

test('linkDestinationSummary drops an exact duplicate key=value pair rather than repeating it', () => {
  const summary = Links.linkDestinationSummary('tg://resolve?domain=attacker_bot&domain=attacker_bot');
  const occurrences = summary.value.split('domain=attacker_bot').length - 1;
  assert.strictEqual(occurrences, 1);
});

test('linkDestinationSummary decodes a percent-encoded parameter name before matching it, since Telegram still reads it', () => {
  // "%64omain" decodes to "domain".
  const summary = Links.linkDestinationSummary('tg://resolve?%64omain=attacker_bot');
  assert.strictEqual(summary.label, 'Opens');
  assert.ok(summary.value.includes('domain=attacker_bot'), 'did not match the percent-encoded param name: ' + summary.value);
});

test('linkDestinationSummary ignores a tg: parameter Telegram does not use to pick a destination', () => {
  const summary = Links.linkDestinationSummary('tg://resolve?unrelated=' + 'z'.repeat(500));
  assert.deepEqual(summary, { label: 'Opens', value: 'resolve' });
});

// A padded value hides whichever end a start-truncated ellipsis drops,
// so linkDestinationSummary must keep both the head and the tail of a
// long value, joined by one ellipsis, not just its start.

test('linkDestinationSummary keeps the tail of a padded tg: url= value, not just its start', () => {
  // A long padded host before the real one would read as the padded host
  // if only the start of the value survived truncation.
  const padding = 'a'.repeat(200);
  const summary = Links.linkDestinationSummary('tg://msg_url?url=https://paypal.com-' + padding + '.evil.example');
  assert.strictEqual(summary.label, 'Opens');
  assert.ok(summary.value.includes('https://paypal.com-'), 'lost the start of the value: ' + summary.value);
  assert.ok(summary.value.includes('.evil.example'), 'lost the end of the value, where the real host sits: ' + summary.value);
  assert.ok(!summary.value.includes(padding), 'kept the whole padded value instead of truncating it');
});

test('linkDestinationSummary keeps the tail of a padded tg: domain= value, not just its start', () => {
  const padding = 'x'.repeat(200);
  const summary = Links.linkDestinationSummary('tg://resolve?domain=' + padding + 'real_bot');
  assert.strictEqual(summary.label, 'Opens');
  assert.ok(summary.value.includes('real_bot'), 'lost the end of the value, the real bot name: ' + summary.value);
  assert.ok(summary.value.includes('xxxx'), 'lost the start of the value entirely: ' + summary.value);
});

test('linkDestinationSummary keeps the tail of the last parameter even once the whole line is capped', () => {
  // Many short, distinct real parameters push the join near the 220-character
  // line cap, so the final truncation (not just the per-value one) must also
  // keep the tail, not silently drop it off the end.
  const padding = 'y'.repeat(260);
  const summary = Links.linkDestinationSummary('mailto:?to=' + padding + 'attacker@example.com');
  assert.ok(summary.value.includes('attacker@example.com'), 'the line cap dropped the tail instead of keeping it: ' + summary.value);
});
