package transcode_test

// soundscrub_test.go checks ScrubStoredSound against fixtures built
// the same way sound_test.go and wav_test.go already do: a stored
// WAV with a planted S/PDIF burst, a plain valid one and an invalid
// file.

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/timlittle/omamessenger/backend/internal/transcode"
)

// wavDataOffset is where validWAVBytes' own data chunk's samples
// start: the fixed 44-byte canonical header this package always
// writes.
const wavDataOffset = 44

// spdifBurstBytes is one valid-looking IEC 61937 burst - preamble
// plus a little payload - the same fixture spdif_test.go plants.
var spdifBurstBytes = []byte{0x72, 0xF8, 0x1F, 0x4E, 0x01, 0x00, 0x60, 0x01, 0x0B, 0x77}

// wavWithBurstAt builds a valid WAV fixture with spdifBurstBytes
// planted dataOffset bytes into the data chunk, so a test can place
// it sample-aligned (0) or not (1).
func wavWithBurstAt(channels, sampleRate, frames, dataOffset int) []byte {
	raw := validWAVBytes(channels, sampleRate, frames)
	copy(raw[wavDataOffset+dataOffset:], spdifBurstBytes)
	return raw
}

func TestScrubStoredSound_BreaksAnAlignedBurst(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "conversation-1.wav")
	if err := os.WriteFile(path, wavWithBurstAt(2, 48000, 100, 0), 0o600); err != nil {
		t.Fatalf("writing fixture: %v", err)
	}

	if err := transcode.ScrubStoredSound(path); err != nil {
		t.Fatalf("ScrubStoredSound() error = %v, want nil", err)
	}

	assertNoSPDIFSync(t, path)
}

func TestScrubStoredSound_BreaksAMisalignedBurst(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "conversation-1.wav")
	if err := os.WriteFile(path, wavWithBurstAt(2, 48000, 100, 1), 0o600); err != nil {
		t.Fatalf("writing fixture: %v", err)
	}

	if err := transcode.ScrubStoredSound(path); err != nil {
		t.Fatalf("ScrubStoredSound() error = %v, want nil", err)
	}

	assertNoSPDIFSync(t, path)
}

func TestScrubStoredSound_LeavesAnOrdinarySoundPlayable(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "conversation-2.wav")
	if err := os.WriteFile(path, validWAVBytes(1, 48000, 200), 0o600); err != nil {
		t.Fatalf("writing fixture: %v", err)
	}

	if err := transcode.ScrubStoredSound(path); err != nil {
		t.Fatalf("ScrubStoredSound() error = %v, want nil", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat after scrub: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600", info.Mode().Perm())
	}
	if info.Size() == 0 {
		t.Errorf("scrubbed file is empty")
	}
	if _, err := os.Stat(path + ".scrub"); !os.IsNotExist(err) {
		t.Errorf("ScrubStoredSound() left a temp file behind")
	}
}

func TestScrubStoredSound_RefusesAndLeavesACorruptFile(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "conversation-3.wav")
	if err := os.WriteFile(path, []byte("not a wav file at all"), 0o600); err != nil {
		t.Fatalf("writing fixture: %v", err)
	}

	if err := transcode.ScrubStoredSound(path); err == nil {
		t.Fatalf("ScrubStoredSound() error = nil, want an error for a corrupt file")
	}

	if _, err := os.Stat(path); err != nil {
		t.Fatalf("ScrubStoredSound() must leave the original file for the caller to remove, stat: %v", err)
	}
	if _, err := os.Stat(path + ".scrub"); !os.IsNotExist(err) {
		t.Errorf("ScrubStoredSound() left a temp file behind")
	}
}

// assertNoSPDIFSync fails t if path's own bytes contain either IEC
// 61937 preamble sequence at any offset, mirroring hasSPDIFSync in
// spdif_test.go, which this black-box test file cannot import.
func assertNoSPDIFSync(t *testing.T, path string) {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading scrubbed file: %v", err)
	}

	patterns := [2][4]byte{
		{0x72, 0xF8, 0x1F, 0x4E},
		{0xF8, 0x72, 0x4E, 0x1F},
	}
	for i := 0; i+4 <= len(data); i++ {
		for _, pat := range patterns {
			if data[i] == pat[0] && data[i+1] == pat[1] && data[i+2] == pat[2] && data[i+3] == pat[3] {
				t.Fatalf("scrubbed file still contains a detectable IEC 61937 preamble at offset %d", i)
			}
		}
	}
}
