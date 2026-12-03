package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// OpenError reports that a link or local file could not be opened
// outside this process. Reason is the only detail that crosses the
// protocol.
type OpenError struct {
	Reason string
	err    error
}

// Error renders the failure for the helper's own logs.
func (e *OpenError) Error() string {
	return fmt.Sprintf("open externally: %s: %v", e.Reason, e.err)
}

// Unwrap exposes the underlying failure for errors.Is/As.
func (e *OpenError) Unwrap() error {
	return e.err
}

// errOpenerNotWired reports that this helper build has no URIOpener.
var errOpenerNotWired = errors.New("no uri opener wired in")

// OpenLink asks the desktop portal to open url with the user's default
// handler, rather than spawning a process whose argv would carry the
// link itself (see docs/decisions.md). url is re-checked against the
// same scheme allow-list the UI applies, and, for tg: and mailto:,
// against the same refusals Links.cannotOpenSafely applies before the
// UI itself would ever offer to open one.
func (c *Commands) OpenLink(ctx context.Context, url string) error {
	if !domain.AllowedLinkURL(url) {
		return fmt.Errorf("%w: link scheme not allowed", ErrInvalidInput)
	}

	if hasPercentEncodedAuthority(url) {
		return fmt.Errorf("%w: link authority is percent-encoded", ErrInvalidInput)
	}

	if isTgOrMailto(url) && (len(url) > maxLinkSummaryLength || tgOrMailtoQueryUnsafe(url)) {
		return fmt.Errorf("%w: link is too long to show in full or carries an unsafe query key", ErrInvalidInput)
	}

	if c.opener == nil {
		return &OpenError{Reason: "unavailable", err: errOpenerNotWired}
	}

	if err := c.opener.Open(ctx, url); err != nil {
		return &OpenError{Reason: "unavailable", err: err}
	}

	return nil
}

// OpenFile asks the desktop portal to open the local file at path with
// its default handler. path must resolve, after symlinks, inside the
// media cache, the outgoing attachment area or the downloads
// directory, or be exactly the key-bindings file; anything else is
// refused as invalid input.
func (c *Commands) OpenFile(ctx context.Context, path string) error {
	if path == "" {
		return fmt.Errorf("%w: path is required", ErrInvalidInput)
	}

	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return fmt.Errorf("%w: path does not exist", ErrInvalidInput)
	}

	if !c.openPathAllowed(resolved) {
		return fmt.Errorf("%w: path is not allowed", ErrInvalidInput)
	}

	if c.opener == nil {
		return &OpenError{Reason: "unavailable", err: errOpenerNotWired}
	}

	if err := c.opener.OpenFile(ctx, resolved); err != nil {
		return &OpenError{Reason: "unavailable", err: err}
	}

	return nil
}

// hasPercentEncodedAuthority reports whether an http(s) url's
// authority (everything between "//" and the first "/", "?" or "#")
// carries a "%": a browser decodes the authority before resolving a
// host, so an ASCII-only authority such as
// "accounts.google.com%2E%65%76%69%6C%2E%63%6F%6D" still opens
// "accounts.google.com.evil.com" even with no non-ASCII or hidden
// rune for AllowedLinkURL to catch. Checked here rather than in
// domain.AllowedLinkURL, which also decides which link spans a
// connector keeps: rejecting there would drop the span entirely
// instead of still asking before it opens.
func hasPercentEncodedAuthority(url string) bool {
	rest, ok := cutHTTPScheme(url)
	if !ok {
		return false
	}

	authority, ok := strings.CutPrefix(rest, "//")
	if !ok {
		return false
	}

	authority, _, _ = strings.Cut(authority, "/")
	authority, _, _ = strings.Cut(authority, "?")
	authority, _, _ = strings.Cut(authority, "#")
	return strings.Contains(authority, "%")
}

// cutHTTPScheme returns url with a leading "http:" or "https:" cut
// off, and reports whether it had one.
func cutHTTPScheme(url string) (rest string, ok bool) {
	scheme, rest, found := strings.Cut(url, ":")
	if !found {
		return "", false
	}

	scheme = strings.ToLower(scheme)
	if scheme != "http" && scheme != "https" {
		return "", false
	}

	return rest, true
}

// maxLinkSummaryLength caps a tg: or mailto: link OpenLink will open.
// This must stay equal to MAX_SUMMARY_LENGTH in ui/lib/Links.js: the
// UI only ever offers to open a link short enough for its dialog to
// show in full, and the helper must refuse exactly what the UI would.
const maxLinkSummaryLength = 300

// urlScheme returns url's lowercase scheme, or "" when it has none.
func urlScheme(url string) string {
	scheme, _, found := strings.Cut(url, ":")
	if !found {
		return ""
	}

	return strings.ToLower(scheme)
}

// isTgOrMailto reports whether url's scheme is "tg" or "mailto".
func isTgOrMailto(url string) bool {
	scheme := urlScheme(url)
	return scheme == "tg" || scheme == "mailto"
}

// tgOrMailtoQueryUnsafe reports whether url's query string carries a
// key written with its own "%" escape, or a key repeated once
// lower-cased: a real tg: or mailto: client resolves whichever the
// decoded, case-folded key actually matches, which may not be the one
// shown first (mirrors Links.js queryKeysUnsafe). A mailto: link has
// no fragment, so its own query runs to the end of url, with a literal
// "#" as part of it; cutting it there, as tg:'s own fragment allows,
// once let a key planted after a "#" slip past this check (the review's
// own "boss@corp.com?body=…#&bcc=attacker@evil.example" case).
func tgOrMailtoQueryUnsafe(url string) bool {
	mark := strings.IndexByte(url, '?')
	if mark < 0 {
		return false
	}

	query := url[mark+1:]
	if urlScheme(url) != "mailto" {
		query, _, _ = strings.Cut(query, "#")
	}

	seen := make(map[string]bool)
	for _, part := range strings.Split(query, "&") {
		if part == "" {
			continue
		}

		rawKey, _, _ := strings.Cut(part, "=")
		if strings.Contains(rawKey, "%") {
			return true
		}

		key := strings.ToLower(rawKey)
		if seen[key] {
			return true
		}

		seen[key] = true
	}

	return false
}

// openPathAllowed reports whether resolved names the key-bindings file
// or lies inside the media cache, the outgoing attachment area or the
// downloads directory. An empty or unset root is skipped, never
// treated as matching everything.
func (c *Commands) openPathAllowed(resolved string) bool {
	if c.keysConfigPath != "" && sameResolvedFile(c.keysConfigPath, resolved) {
		return true
	}

	for _, root := range []string{c.mediaCacheDir, c.outgoingDir, c.downloadsDir} {
		if root != "" && resolvedWithinRoot(root, resolved) {
			return true
		}
	}

	return false
}

// sameResolvedFile reports whether root, once symlinks are followed,
// names the same file as resolved.
func sameResolvedFile(root, resolved string) bool {
	rootResolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		return false
	}

	return rootResolved == resolved
}

// resolvedWithinRoot reports whether resolved lies strictly inside
// root, once root's own symlinks are followed too.
func resolvedWithinRoot(root, resolved string) bool {
	rootResolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		return false
	}

	rel, err := filepath.Rel(rootResolved, resolved)
	if err != nil {
		return false
	}

	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
