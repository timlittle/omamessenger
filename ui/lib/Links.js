.pragma library

// Links.js: the checks every local or remote link this UI opens goes
// through before Qt.openUrlExternally (see WindowController.openExternalLink
// and tests/unit/openurl-coverage.test.cjs). isAllowed is the
// allow-list check for a remote URL; fileURL percent-encodes a local
// path into a "file://" URL. needsConfirmation and resolveClickedLink
// back the question asked before opening a link whose visible text
// does not match where it actually goes.

.import "Format.js" as Format

// isAllowed reports whether url is safe to open, reusing the same
// rule a message's own formatting span checks (see Format.spanURL).
function isAllowed(url) {
  return Format.spanURL(url) !== '';
}

// REFUSED_LINK_MESSAGE is the short, safe text shown instead of a
// link's real target once isAllowed has refused a URL outright.
var REFUSED_LINK_MESSAGE = 'This link has hidden or unusual characters and was not opened';

// TOO_LONG_LINK_MESSAGE is the short, safe text shown instead of a
// tg: or mailto: link's own destination once it is too long to show
// in full (see Links.linkDestinationSummary's "tooLong").
var TOO_LONG_LINK_MESSAGE = "This link is too long to show in full, so it can't be opened from here";

// fileURL returns a "file://" URL for the local absolute path, with
// each segment percent-encoded so characters like '#' or '?' can't
// break Qt's own URL parsing (see tests/unit/openurl-coverage.test.cjs).
function fileURL(path) {
  if (!path) {
    return '';
  }

  return 'file://' + path.split('/').map(encodeURIComponent).join('/');
}

// trimTrailingSlashes drops every "/" at text's end, scanning back in
// a loop rather than a regex like /\/+$/, which backtracks quadratically
// on a long run of slashes (a security review found this exploitable).
function trimTrailingSlashes(text) {
  let end = text.length;
  while (end > 0 && text[end - 1] === '/') {
    end--;
  }

  return text.slice(0, end);
}

// targetParts splits text into {scheme, host, path}, with http, https
// and no scheme folded into one "web" scheme, the scheme and host
// case-folded and a leading "www." on the host dropped, and the path
// stripped of a trailing slash but kept case-sensitive, since short
// links and invite codes are case-sensitive. The scheme is any RFC
// 3986 "scheme:" prefix (a letter, then letters, digits, "+", "-" or
// "."), not only one followed by "//": a label reading
// "https://mailto:victim@example.com" used to fold "mailto:" into an
// ordinary web host, matching the mailto: url it really opens with no
// question. A scheme with no "//" authority (mailto:, or tg: written
// without one) has no host to extract, so its whole remainder becomes
// the path instead. A "name:" prefix is not treated as a scheme at
// all when what follows is only digits then the end, "/", "?" or "#",
// AND name is not one of Format.LINK_SCHEMES: that shape is a bare
// host:port ("example.com:8080/page", "localhost:3000"), not a real
// scheme, and reading it as one stopped such a label from ever
// matching its own "https://" url. A scheme this app recognises, such
// as "mailto:25" or "tg:8080", is always a scheme even when digits
// follow it the same way a port would: otherwise "mailto:25/x@evil.com"
// and "https://mailto:25/x@evil.com" folded to the same host:port and
// matched each other's label with no question asked. normalizeTarget
// and previewTarget share this so a host or path comparison never
// drifts from how the two whole targets are compared.
function targetParts(text) {
  const trimmed = (text || '').trim();
  const match = /^([a-zA-Z][a-zA-Z0-9+.-]*):/.exec(trimmed);
  const isKnownScheme = match !== null && Format.LINK_SCHEMES.includes(match[1].toLowerCase() + ':');
  const isPort = match !== null && !isKnownScheme && /^\d+($|[/?#])/.test(trimmed.slice(match[0].length));
  const rawScheme = (match && !isPort) ? match[1].toLowerCase() : '';
  const afterScheme = (match && !isPort) ? trimmed.slice(match[0].length) : trimmed;
  const web = rawScheme === '' || rawScheme === 'http' || rawScheme === 'https';
  const scheme = web ? 'web' : rawScheme;

  if (match && !isPort && !afterScheme.startsWith('//')) {
    return { scheme, host: '', path: trimTrailingSlashes(afterScheme) };
  }

  const rest = afterScheme.startsWith('//') ? afterScheme.slice(2) : afterScheme;
  const cut = rest.search(/[/?#]/);
  const host = (cut < 0 ? rest : rest.slice(0, cut)).toLowerCase().replace(/^www\./, '');
  const path = cut < 0 ? '' : rest.slice(cut);

  return { scheme, host, path: trimTrailingSlashes(path) };
}

// normalizeTarget reduces text to "scheme|host|path" for sameTarget
// (see targetParts for what each part folds together).
function normalizeTarget(text) {
  const { scheme, host, path } = targetParts(text);
  return `${scheme}|${host}|${path}`;
}

// sameTarget reports whether displayText and url name the same
// destination once normalizeTarget's own slack is allowed for.
function sameTarget(displayText, url) {
  return normalizeTarget(displayText) === normalizeTarget(url);
}

// splitQuery separates a targetParts path from its own query string
// (without the leading "?"), so the query's parameters can be
// compared as a set rather than as an ordered string.
function splitQuery(path) {
  const mark = path.indexOf('?');
  return mark < 0 ? { base: path, query: '' } : { base: path.slice(0, mark), query: path.slice(mark + 1) };
}

// sortedParams reduces a query string to its "&"-separated parameters
// sorted, so a site that reports its own preview url with the same
// parameters in a different order still compares equal.
function sortedParams(query) {
  return query.split('&').filter((part) => part !== '').sort().join('&');
}

// samePage reports whether aURL and bURL name the exact same page:
// the same scheme, host and path (see targetParts), with the query's
// own parameters compared as a set so a site that reorders them (as a
// preview card's own url sometimes does) still counts as the same
// page. A shared host with a different path, or no match at all, is
// not the same page - that is for the caller to treat as suspicious.
function samePage(aURL, bURL) {
  const a = targetParts(aURL);
  const b = targetParts(bURL);
  if (a.scheme !== b.scheme || a.host !== b.host) {
    return false;
  }

  const aPath = splitQuery(a.path);
  const bPath = splitQuery(b.path);
  return aPath.base === bPath.base && sortedParams(aPath.query) === sortedParams(bPath.query);
}

// explicitScheme returns the lowercase http/https scheme text starts
// with, or '' when it has none - unlike targetParts, which folds http,
// https and no scheme into one "web" bucket for the host/path compare.
function explicitScheme(text) {
  const match = /^(https?):\/\//i.exec((text || '').trim());
  return match ? match[1].toLowerCase() : '';
}

// schemeDowngrade reports whether displayText and url both name an
// explicit http(s) scheme and those schemes differ: a label that says
// "https://" but really opens "http://" reads as encrypted while
// opening in the clear, where anyone on the network path can serve
// their own page under that same host name. A label with no scheme
// still matches either, as sameTarget already allows.
function schemeDowngrade(displayText, url) {
  const shown = explicitScheme(displayText);
  const real = explicitScheme(url);
  return shown !== '' && real !== '' && shown !== real;
}

// isQueryMailto reports whether url is a mailto: link carrying a query
// string, which can silently prefill a recipient, subject or body.
function isQueryMailto(url) {
  return /^mailto:/i.test(url || '') && url.includes('?');
}

// hasUserinfo reports whether an http(s) url's authority carries a
// userinfo part (anything before an "@"): a browser treats everything
// up to the last "@" as a username and opens whatever comes after it,
// so "https://accounts.google.com@evil.example/login" reads as the
// first host but really opens the second. Checked on the raw authority
// text, before any lookalike character (a slash look-alike such as
// U+2215) could be mistaken for a path boundary that hides it.
function hasUserinfo(url) {
  const match = /^https?:\/\//i.exec(url || '');
  if (!match) {
    return false;
  }

  const authority = url.slice(match[0].length).split(/[/?#]/, 1)[0];
  return authority.includes('@');
}

// hasNonASCIIHost reports whether url's own authority host carries any
// non-ASCII character: a lookalike domain (Cyrillic "а" for Latin
// "a") reads identical to the real one even once its text matches its
// own href exactly, so sameTarget alone would never catch it.
function hasNonASCIIHost(url) {
  return /[^\x00-\x7f]/.test(urlHost(url));
}

// hasPercentEncodedAuthority reports whether an http(s) url's
// authority (everything between "//" and the first "/", "?" or "#")
// carries a "%": a browser decodes the authority before resolving a
// host, so an ASCII-only authority such as
// "accounts.google.com%2E%65%76%69%6C%2E%63%6F%6D" still opens
// "accounts.google.com.evil.com" even though hasNonASCIIHost's own
// check of the literal text sees nothing unusual. Checked on the raw
// text, never decoded, since decoding here would just repeat the
// browser's own trick.
function hasPercentEncodedAuthority(url) {
  const match = /^https?:\/\//i.exec(url || '');
  if (!match) {
    return false;
  }

  const authority = url.slice(match[0].length).split(/[/?#]/, 1)[0];
  return authority.includes('%');
}

// MAX_TRUSTED_HOST_LENGTH is how long a host can be before a row that
// elides to fit a narrow list (the link chooser, say) could show a
// genuine-looking start while cutting off the part that actually
// decides where the link goes: the registrable domain, always at the
// host's end. Comfortably below what still fits at the window's own
// minimum width.
var MAX_TRUSTED_HOST_LENGTH = 40;

// hostTooLongToShow reports whether url's own host is long enough
// that a label eliding it to fit a narrow row cannot be trusted to
// still show the part that matters (see MAX_TRUSTED_HOST_LENGTH).
function hostTooLongToShow(url) {
  return urlHost(url).length > MAX_TRUSTED_HOST_LENGTH;
}

// needsConfirmation reports whether a link's visible text could
// mislead about where it actually goes, or the link is one
// cannotOpenSafely would refuse outright even once confirmed (so the
// dialog is still reached, offering only Copy, rather than the
// one-click path opening it first): a query-string mailto (see
// isQueryMailto), a suspicious anchor flagged by Format.js (a bidi
// character, or a span cut short of a full URL), a host with a
// non-ASCII character (see hasNonASCIIHost), a percent-encoded
// authority (see hasPercentEncodedAuthority), a userinfo part that
// hides the real host (see hasUserinfo), a label whose own explicit
// scheme differs from the address's (see schemeDowngrade), a host too
// long for a narrow row to show safely (see hostTooLongToShow), or a
// textual mismatch (see sameTarget).
function needsConfirmation(displayText, url, suspicious = false) {
  return suspicious || cannotOpenSafely(url) || isQueryMailto(url) || hasNonASCIIHost(url) || hasUserinfo(url) ||
    hasPercentEncodedAuthority(url) || schemeDowngrade(displayText, url) || hostTooLongToShow(url) || !sameTarget(displayText, url);
}

// resolveClickedLink turns href, from Qt's onLinkActivated, into
// {url, displayText} by resolving it to one of Format.messageHtml's
// own numbered anchors (see Format.linkHref), never by matching a URL
// against a span, since two spans can share one URL with different
// text. An href that can't be resolved falls back to isAllowed with
// an empty displayText, so the caller always confirms rather than
// opens it unquestioned; one isAllowed rejects resolves to null.
function resolveClickedLink(href, text, mentions, spans) {
  const anchors = Format.messageLinkAnchors(text, mentions, spans);
  const index = Format.linkIndexFromHref(href);
  if (index >= 0 && index < anchors.length) {
    return anchors[index];
  }

  return isAllowed(href) ? { url: href, displayText: '' } : null;
}

// urlHost returns url's authority host, exactly as spelled (never
// decoded or resolved, since decoding itself could be spoofed), or ""
// for a URL with no "//" authority. The real host is whatever comes
// after the LAST unescaped "@", matching how a browser resolves one,
// so userinfo padding with a fake domain can never hide it (see
// docs/decisions.md). Assumes isAllowed already rejected any
// backslash in the authority, which a browser's WHATWG parser treats
// differently from "/".
function urlHost(url) {
  const afterScheme = (url || '').replace(/^[a-zA-Z][a-zA-Z0-9+.-]*:/, '');
  if (!afterScheme.startsWith('//')) {
    return '';
  }

  const authority = afterScheme.slice(2).split(/[/?#]/, 1)[0];
  const host = authority.slice(authority.lastIndexOf('@') + 1);
  return host.replace(/:\d*$/, '');
}

// hostForDisplay returns host unchanged if pure ASCII, or with every
// non-ASCII character spelled out as "\uXXXX" instead of rendered as
// a glyph: a lookalike domain (Cyrillic "а" for Latin "a") would
// otherwise read identical to the real one in LinkOpenConfirm.
function hostForDisplay(host) {
  if (/^[\x00-\x7f]*$/.test(host)) {
    return host;
  }

  return Array.from(host)
    .map((ch) => (ch.codePointAt(0) <= 0x7f ? ch : '\\u{' + ch.codePointAt(0).toString(16) + '}'))
    .join('');
}

// MAX_SUMMARY_LENGTH bounds a tg: link's whole raw URL, or a mailto:
// link's joined recipients, shown on the dialog's never-elided line.
// A security review found the old design (decode, then truncate each
// value and the whole line) let a planted parameter hide between
// padding or pose as another one. The new rule is "show it all or
// refuse": anything this short is shown completely, and anything
// longer can't be opened from here at all (see tgDestinationSummary
// and mailtoDestinationSummary), so there is no cut point left for a
// planted parameter to hide behind. 300 comfortably fits a real tg:
// link or a handful of real recipients while staying well short of
// what a message bubble would wrap across many lines. Measured in
// UTF-8 bytes (see byteLength), matching the helper's own len(url) in
// Go, so the two sides never disagree on what is too long to open.
var MAX_SUMMARY_LENGTH = 300;

// byteLength returns text's length in UTF-8 bytes, not UTF-16 code
// units: the helper counts len(url) in Go, which is bytes, so a link
// right at MAX_SUMMARY_LENGTH must be judged the same way on both
// sides or a non-ASCII link short enough for one becomes too long for
// the other. QML's JS engine has no TextEncoder to measure this with.
function byteLength(text) {
  let bytes = 0;
  for (const ch of text) {
    const code = ch.codePointAt(0);
    if (code <= 0x7f) {
      bytes += 1;
    } else if (code <= 0x7ff) {
      bytes += 2;
    } else if (code <= 0xffff) {
      bytes += 3;
    } else {
      bytes += 4;
    }
  }

  return bytes;
}

// escapeUnprintable makes every character that is not visible,
// printable ASCII (0x21-0x7e) show as "\u{codepoint}" instead of its
// own glyph: a control character, a bidi override, a hidden
// formatting mark, any non-ASCII character or plain whitespace could
// otherwise rewrite or hide part of the line it sits on.
function escapeUnprintable(text) {
  return Array.from(text).map((ch) => {
    const code = ch.codePointAt(0);
    return (code >= 0x21 && code <= 0x7e) ? ch : '\\u{' + code.toString(16) + '}';
  }).join('');
}

// decodePercent returns text percent-decoded, or text unchanged if it
// is not valid percent-encoding: a malformed sequence should not throw,
// just show as written.
function decodePercent(text) {
  try {
    return decodeURIComponent(text);
  } catch (e) {
    return text;
  }
}

// queryOf cuts rest (everything after a URI's scheme) down to its
// query string, dropping any path and fragment: used for tg:, which
// can carry a real "#" fragment after its own query.
function queryOf(rest) {
  const hash = rest.indexOf('#');
  const noFragment = hash < 0 ? rest : rest.slice(0, hash);
  const mark = noFragment.indexOf('?');
  return mark < 0 ? '' : noFragment.slice(mark + 1);
}

// mailtoQueryOf returns everything in rest after its own first "?": a
// mailto: URI has no fragment, so cutting at "#" first, as queryOf
// does for tg:, once let a bcc planted after a "#" hide from the
// query-key checks entirely, while the helper's own check (everything
// after the first "?") still caught it - letting the window offer
// "Open anyway" for a link the helper then refused outright.
function mailtoQueryOf(rest) {
  const mark = rest.indexOf('?');
  return mark < 0 ? '' : rest.slice(mark + 1);
}

// rawQueryKeys returns every key of a query string exactly as
// written, before any decoding: tgKeysUnsafe and mailtoKeysUnsafe both
// need the raw form to catch a key written with its own %XX escape,
// something decodePercent would already have hidden.
function rawQueryKeys(query) {
  if (!query) {
    return [];
  }

  return query.split('&').filter((part) => part !== '').map((part) => {
    const eq = part.indexOf('=');
    return eq < 0 ? part : part.slice(0, eq);
  });
}

// queryKeysUnsafe reports whether query carries a parameter name that
// could resolve differently than it reads: a real tg: or mailto:
// client decodes a query key before matching it, so a key written
// with its own %XX escape can quietly resolve to a different, real
// parameter than the one shown (see the review's own "%64omain"
// case), and two keys that only differ by escaping or letter case
// point at the same real parameter, so whichever the client actually
// uses might not be the one shown first (the same risk the helper's
// own tgOrMailtoQueryUnsafe checks for both schemes alike).
function queryKeysUnsafe(query) {
  const seen = new Set();
  for (const rawKey of rawQueryKeys(query)) {
    if (rawKey.includes('%')) {
      return true;
    }

    const key = decodePercent(rawKey).toLowerCase();
    if (seen.has(key)) {
      return true;
    }

    seen.add(key);
  }

  return false;
}

// tgKeysUnsafe reports whether url's own query string (see queryOf)
// is unsafe to trust (see queryKeysUnsafe).
function tgKeysUnsafe(url) {
  const mark = url.indexOf('?');
  return mark < 0 ? false : queryKeysUnsafe(queryOf(url.slice(mark)));
}

// mailtoKeysUnsafe reports whether query, a mailto: link's own query
// string (see mailtoQueryOf), is unsafe to trust (see
// queryKeysUnsafe): a repeated key such as "?cc=a&cc=b", or "Bcc" and
// "bcc" together, is refused the same as one written with its own %XX
// escape, matching the helper's own check.
function mailtoKeysUnsafe(query) {
  return queryKeysUnsafe(query);
}

// tgDestinationSummary shows url, a whole tg: link exactly as
// received, never decoded: decoding a value could itself turn a
// harmless-looking percent-encoded parameter into one that reads as a
// separate pair (see escapeUnprintable for what is made visible
// instead). Returns {..., tooLong: true} with no value once url is
// longer than MAX_SUMMARY_LENGTH or its own query keys are unsafe to
// trust (see tgKeysUnsafe), since there is then no safe way to show it
// in full - the caller must refuse to open it rather than show any cut
// or partial version.
function tgDestinationSummary(url) {
  if (byteLength(url) > MAX_SUMMARY_LENGTH || tgKeysUnsafe(url)) {
    return { label: 'Opens', value: '', tooLong: true };
  }

  return { label: 'Opens', value: escapeUnprintable(url), tooLong: false };
}

// mailtoDestinationSummary shows url, a whole mailto: URI exactly as
// received, never decoded or summarized to its recipients alone:
// cutting the line at "#" once let a planted parameter hide after it
// (see escapeUnprintable for what is made visible instead). Returns
// {..., tooLong: true} with no value once url is longer than
// MAX_SUMMARY_LENGTH or its own query keys are unsafe to trust (see
// mailtoKeysUnsafe), since there is then no safe way to show it in
// full.
function mailtoDestinationSummary(url) {
  const query = mailtoQueryOf(url.slice(url.indexOf(':') + 1));
  if (byteLength(url) > MAX_SUMMARY_LENGTH || mailtoKeysUnsafe(query)) {
    return { label: 'Opens', value: '', tooLong: true };
  }

  return { label: 'Opens', value: escapeUnprintable(url), tooLong: false };
}

// linkDestinationSummary gives the dialog's never-elided line for
// where url really goes: the host for http(s), and the whole raw link
// for tg: and mailto:. Returns null when there is nothing meaningful
// to show (an http(s) link with no authority); otherwise always
// carries "tooLong", true when url can't be shown in full at all -
// including an http(s) authority that carries a "%", which could
// decode to a different host than it shows (see
// hasPercentEncodedAuthority) - in which case value is empty and the
// caller must refuse to open it rather than show or offer to open any
// partial version.
function linkDestinationSummary(url) {
  const text = (url || '').trim();
  const match = /^([a-zA-Z][a-zA-Z0-9+.-]*):/.exec(text);
  const scheme = match ? match[1].toLowerCase() : '';

  if (scheme === 'tg') {
    return tgDestinationSummary(text);
  }

  if (scheme === 'mailto') {
    return mailtoDestinationSummary(text);
  }

  if (hasPercentEncodedAuthority(text)) {
    return { label: 'Domain', value: '', tooLong: true };
  }

  const host = urlHost(text);
  return host ? { label: 'Domain', value: hostForDisplay(host), tooLong: false } : null;
}

// previewHost returns the real host a link-preview card opens, for
// the slot that used to show the page's own claimed site name: that
// claim (its og:site_name) is the linked page's own choice, not
// evidence of where it goes, so showing it in the domain's place let
// a lookalike host borrow a trusted name (see docs/decisions.md).
// Falls back to url itself when there is no host to show at all (a
// tg: or mailto: link, or one too long for linkDestinationSummary to
// show in full), the same fallback the link chooser already uses.
function previewHost(url) {
  const summary = linkDestinationSummary(url);
  return summary && !summary.tooLong ? summary.value : (url || '');
}

// cannotOpenSafely reports whether url must never be opened through
// the "Open anyway"/"y" path: either Links.isAllowed already refuses
// it outright, or its own destination summary is too long to show in
// full (see linkDestinationSummary), the same case LinkOpenConfirm.qml
// already leaves off its own choices - checked again here so a stray
// key binding can never bypass that by calling the open path directly.
function cannotOpenSafely(url) {
  if (!isAllowed(url)) {
    return true;
  }

  const summary = linkDestinationSummary(url);
  return summary !== null && summary.tooLong === true;
}

// previewDisplayText returns url itself only when it is the exact
// visible text of one of the message's own rendered link anchors (see
// Format.messageLinkAnchors) — never a mere href or substring match,
// both of which a sender could spoof (see docs/decisions.md).
// Otherwise returns the card's title, since an unshown URL must be
// confirmed before it opens.
function previewDisplayText(url, messageText, mentions, spans, title) {
  const anchors = Format.messageLinkAnchors(messageText || '', mentions, spans);
  if (url && anchors.some((a) => a.displayText === url)) return url;

  return title || 'Link preview';
}

// previewTarget decides what Enter on a highlighted link-preview
// message, and a click on its card, both actually open. A site often
// hands back its own link reordered or otherwise rewritten (a query
// string's fields in a different order, say) as previewUrl, even
// though the message's own text already links to that same page: when
// it does, that text anchor is what opens - the same one "o" would
// open, its own suspicious flag carried along. A text link sharing
// only the preview's host, or no match at all, is not enough: a
// sender can attach a preview for one page on a host while linking a
// different page on that same host (see docs/decisions.md), and the
// card's title and image are the preview page's own claim, not proof
// of where the text link goes. Only when the text names the exact
// same page does that text anchor stand in for the preview's own url.
// Otherwise the preview's own url still opens, through
// previewDisplayText - and that always asks first, since nothing in
// the message text can confirm a page's own claimed title.
function previewTarget(previewUrl, messageText, mentions, spans, title) {
  const anchors = Format.messageLinkAnchors(messageText || '', mentions, spans);
  const matched = anchors.find((a) => samePage(a.url, previewUrl));

  if (matched) {
    return { url: matched.url, displayText: matched.displayText, suspicious: matched.suspicious === true };
  }

  return {
    url: previewUrl,
    displayText: previewDisplayText(previewUrl, messageText, mentions, spans, title),
    suspicious: true
  };
}
