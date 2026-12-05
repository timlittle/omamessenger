package transcode

// soundscrub.go rebuilds a WAV already sitting in the helper's sound
// store, for sounds stored before breakSPDIFBursts existed (see
// docs/decisions.md): there is no original source left to re-run
// through Sound, so the stored file itself has to be scrubbed.

import (
	"errors"
	"fmt"
	"os"
)

// scrubTempSuffix names ScrubStoredSound's own temporary file,
// written next to path before the atomic rename that replaces it.
const scrubTempSuffix = ".scrub"

// ScrubStoredSound rebuilds path - a WAV this package's own Sound
// profile wrote into the sound store - in place, breaking any S/PDIF
// burst hidden in its own PCM samples. It validates path exactly as
// Sound's own rebuild step would, and refuses, without touching path,
// anything that is not a canonical Sound-profile WAV within the
// Sound profile's own size cap.
func ScrubStoredSound(path string) error {
	tmp := path + scrubTempSuffix
	if err := os.Remove(tmp); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%w: clearing old scrub temp file: %w", ErrFailed, err)
	}

	if err := rebuildWAV(path, tmp, soundSampleRate, soundMaxOutputBytes); err != nil {
		if rmErr := os.Remove(tmp); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
			return fmt.Errorf("%w: removing failed scrub temp file: %w", ErrFailed, rmErr)
		}
		return err
	}

	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("%w: replacing scrubbed sound: %w", ErrFailed, err)
	}
	return nil
}
