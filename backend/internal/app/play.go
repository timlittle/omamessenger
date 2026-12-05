package app

// play.go builds a message's in-window play copy, the sandboxed
// transcoder's re-encoded version of a video, voice note or audio
// message, the only file the UI ever plays in place (see
// docs/decisions.md). A failed transcode is never an error: FetchMedia
// just reports no playPath, and the UI falls back to opening the
// original externally.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"

	"github.com/timlittle/omamessenger/backend/internal/domain"
	"github.com/timlittle/omamessenger/backend/internal/transcode"
)

// playDurationCapSeconds bounds a message's claimed duration before
// playCopy will even try to transcode it, matching the Video,
// Animation and Audio profiles' own encode cap, so a longer claim
// skips the transcode rather than produce a silently truncated copy
// (see docs/decisions.md).
const playDurationCapSeconds = 600

// playProfileFunc is one of Transcoder's five methods.
type playProfileFunc func(ctx context.Context, in, outDir string) (string, error)

// playCopy prepares m's in-window play copy from original, building it
// once and sharing it with later play fetches via the media cache's
// per-id lock. Returns "" whenever there is nothing to play: a kind
// play doesn't apply to, an over-long duration, a message that already
// failed once this run, or the transcoder failing now.
func (c *Commands) playCopy(ctx context.Context, m domain.Message, original string) string {
	profile, ok := c.playProfile(m)
	if !ok {
		return ""
	}
	if m.Media.Duration > playDurationCapSeconds {
		return ""
	}

	id := playCopyID(m)
	if c.refusedPlay.refused(id) {
		return ""
	}

	path, err := c.transcodedPlayCopy(ctx, m, original, profile)
	if err != nil {
		c.logPlayFailure(m, err)
		c.refusedPlay.remember(id)
		return ""
	}

	return path
}

// oldAudioPlaySuffix is the voice and audio play copy suffix used
// before the fix that scrubs an S/PDIF burst out of every rebuilt WAV
// (see docs/decisions.md): a copy still cached under it predates that
// scrub and must never be served again, so playCopySuffix now uses
// audioPlaySuffix for those two kinds instead, and
// isOldAudioPlayCopyName sweeps away whatever is left under this one.
const oldAudioPlaySuffix = "-play"

// audioPlaySuffix is the current voice and audio play copy suffix,
// versioned so a file a pre-scrub build left under oldAudioPlaySuffix
// can never be found by a lookup under this one and served unscrubbed.
const audioPlaySuffix = "-play2"

// playCopyID returns the cache slot m's play copy is kept under: a
// suffix on cacheIdentity(m) distinct enough that a lookup for the
// original can never resolve to this derived copy (see
// docs/decisions.md).
func playCopyID(m domain.Message) string {
	return cacheIdentity(m) + playCopySuffix(m)
}

// playCopySuffix is playCopyID's own suffix for m's kind: video and
// animated-video copies, never affected by the S/PDIF scrub, keep the
// original "-play" suffix; voice and audio copies use the versioned
// audioPlaySuffix instead.
func playCopySuffix(m domain.Message) string {
	switch m.Media.Kind {
	case domain.MediaVoice, domain.MediaAudio:
		return audioPlaySuffix
	default:
		return "-play"
	}
}

// oldAudioPlayCopyPattern matches a voice or audio play copy's cache
// file name from before the S/PDIF scrub: <id>.voice-play.<ext> or
// <id>.audio-play.<ext>. It is anchored on the kind plus
// oldAudioPlaySuffix so it can never also match a video's own,
// unchanged "-play" copy or the new audioPlaySuffix name.
var oldAudioPlayCopyPattern = regexp.MustCompile(`\.(?:` + domain.MediaVoice + `|` + domain.MediaAudio + `)` + oldAudioPlaySuffix + `\.[^./]+$`)

// isOldAudioPlayCopyName reports whether name is a voice or audio play
// copy cached before the S/PDIF scrub, so SweepOldAudioPlayCopies can
// remove it: no lookup can ever find a file under this name again.
func isOldAudioPlayCopyName(name string) bool {
	return oldAudioPlayCopyPattern.MatchString(name)
}

// mediaSweeper is the optional capability a MediaCache may offer:
// removing every cached file a match function selects. The real
// cache.Cache implements it; SweepOldAudioPlayCopies is a quiet no-op
// against a test double that does not.
type mediaSweeper interface {
	SweepMatching(ctx context.Context, match func(name string) bool) (int, error)
}

// SweepOldAudioPlayCopies removes every voice or audio play copy still
// cached under its pre-S/PDIF-scrub name (see docs/decisions.md), so
// an old, unscrubbed copy already on disk from before the fix can
// never be found and served again. Returns how many were removed; call
// once at startup.
func (c *Commands) SweepOldAudioPlayCopies(ctx context.Context) (int, error) {
	sweeper, ok := c.cache.(mediaSweeper)
	if !ok {
		return 0, nil
	}

	return sweeper.SweepMatching(ctx, isOldAudioPlayCopyName)
}

// playProfile returns the Transcoder method m's kind plays through,
// and true; false for a kind play doesn't apply to, or no Transcoder.
func (c *Commands) playProfile(m domain.Message) (playProfileFunc, bool) {
	if c.transcoder == nil || m.Media == nil {
		return nil, false
	}

	switch m.Media.Kind {
	case domain.MediaVideo:
		if m.Media.Animated {
			return c.transcoder.Animation, true
		}
		return c.transcoder.Video, true
	case domain.MediaVoice, domain.MediaAudio:
		return c.transcoder.Audio, true
	default:
		return nil, false
	}
}

// transcodedPlayCopy returns the path of m's play copy, filling it
// once by running profile against original and moving the result into
// the media cache, under playCopyID with whatever extension the
// transcoder actually produced.
func (c *Commands) transcodedPlayCopy(ctx context.Context, m domain.Message, original string, profile playProfileFunc) (string, error) {
	id := playCopyID(m)
	var ext string

	fill := func(ctx context.Context, dst string) error {
		out, err := profile(ctx, original, c.transcodeJobRoot)
		if err != nil {
			return err
		}
		defer os.RemoveAll(filepath.Dir(out))

		ext = filepath.Ext(out)
		return os.Rename(out, dst)
	}
	nameFor := func(string) (string, error) {
		return id + ext, nil
	}

	return c.cache.FetchNamed(ctx, id, fill, nameFor)
}

// playFailureCategory is the safe word logPlayFailure records for one
// of transcode's sentinel errors, never the error's own text (see
// privacy.md).
func playFailureCategory(err error) string {
	switch {
	case errors.Is(err, transcode.ErrUnavailable):
		return "play-unavailable"
	case errors.Is(err, transcode.ErrTimeout):
		return "play-timeout"
	case errors.Is(err, transcode.ErrTooLong):
		return "play-too-long"
	default:
		return "play-failed"
	}
}

// logPlayFailure records a play copy that could not be built, as the
// safe failure class only, never a path or ffmpeg's own output (see
// privacy.md). Not a *MediaFetchError: the fetch still succeeds
// overall, just without a playPath.
func (c *Commands) logPlayFailure(m domain.Message, err error) {
	category := playFailureCategory(err)
	c.recentErrors.record(category)

	if c.logger == nil {
		return
	}

	kind := ""
	if m.Media != nil {
		kind = m.Media.Kind
	}

	c.logger.Printf("media: play copy failed (kind=%s, reason=%s)", kind, category)
}
