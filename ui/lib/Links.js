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
// links and invite codes are case-sensitive. normalizeTarget and
// previewTarget share this so a host or path comparison never drifts
// from how the two whole targets are compared.
function targetParts(text) {
  const trimmed = (text || '').trim();
  const match = /^([a-z][a-z0-9+.-]*):\/\//i.exec(trimmed);
  const scheme = match ? match[1].toLowerCase() : '';
  const rest = match ? trimmed.slice(match[0].length) : trimmed;
  const cut = rest.search(/[/?#]/);
  const host = (cut < 0 ? rest : rest.slice(0, cut)).toLowerCase().replace(/^www\./, '');
  const path = cut < 0 ? '' : rest.slice(cut);
  const web = scheme === '' || scheme === 'http' || scheme === 'https';

  return { scheme: web ? 'web' : scheme, host, path: trimTrailingSlashes(path) };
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

// needsConfirmation reports whether a link's visible text could
// mislead about where it actually goes: a query-string mailto (see
// isQueryMailto), a suspicious anchor flagged by Format.js (a bidi
// character, or a span cut short of a full URL), a host with a
// non-ASCII character (see hasNonASCIIHost), a userinfo part that
// hides the real host (see hasUserinfo), a label whose own explicit
// scheme differs from the address's (see schemeDowngrade), or a
// textual mismatch (see sameTarget).
function needsConfirmation(displayText, url, suspicious = false) {
  return suspicious || isQueryMailto(url) || hasNonASCIIHost(url) || hasUserinfo(url) ||
    schemeDowngrade(displayText, url) || !sameTarget(displayText, url);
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

// previewSuspicious reports whether url matches one of the message's
// own rendered anchors (see Format.messageLinkAnchors) that is itself
// flagged suspicious: a preview card standing in for a cut-short or
// bidi-hidden link must ask before opening exactly as a click on that
// link's own text would have.
function previewSuspicious(url, messageText, mentions, spans) {
  const anchors = Format.messageLinkAnchors(messageText || '', mentions, spans);
  const anchor = anchors.find((a) => a.displayText === url);
  return anchor ? anchor.suspicious === true : false;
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
// though the message's own text already links to that same site: when
// it does, that text anchor is what opens - the same one "o" would
// open, its own suspicious flag carried along - preferring whichever
// shares the preview's path, else the first. Only when the text names
// no link to that host at all does the preview's own url still open,
// through previewDisplayText and previewSuspicious as before.
function previewTarget(previewUrl, messageText, mentions, spans, title) {
  const previewParts = targetParts(previewUrl);
  const anchors = Format.messageLinkAnchors(messageText || '', mentions, spans);
  const sameHost = previewParts.host ? anchors.filter((a) => targetParts(a.url).host === previewParts.host) : [];

  if (sameHost.length > 0) {
    const matched = sameHost.find((a) => targetParts(a.url).path === previewParts.path) || sameHost[0];
    return { url: matched.url, displayText: matched.displayText, suspicious: matched.suspicious === true };
  }

  return {
    url: previewUrl,
    displayText: previewDisplayText(previewUrl, messageText, mentions, spans, title),
    suspicious: previewSuspicious(previewUrl, messageText, mentions, spans)
  };
}
