package transcode

// spdif_test.go tests breakSPDIFBursts directly, as an internal test:
// it needs to assert on the byte-level sync pattern itself, which the
// public Audio/Sound API has no way to ask the sandboxed ffmpeg to
// produce on purpose.

import (
	"bytes"
	"path/filepath"
	"testing"
)

// hasSPDIFSync reports whether data contains either IEC 61937
// preamble byte sequence at any offset, the same way FFmpeg's WAV
// demuxer probe looks for one: both orders, not only sample-aligned.
func hasSPDIFSync(data []byte) bool {
	for i := 0; i+4 <= len(data); i++ {
		for _, pat := range spdifSyncPatterns {
			if bytes.Equal(data[i:i+4], pat[:]) {
				return true
			}
		}
	}
	return false
}

func TestBreakSPDIFBursts(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		build func() []byte
	}{
		"aligned burst at the start": {
			build: func() []byte {
				return append([]byte{0x72, 0xF8, 0x1F, 0x4E}, make([]byte, 20)...)
			},
		},
		"misaligned burst, one byte in": {
			build: func() []byte {
				return append([]byte{0}, append([]byte{0x72, 0xF8, 0x1F, 0x4E}, make([]byte, 20)...)...)
			},
		},
		"byte-swapped burst": {
			build: func() []byte {
				return append([]byte{0xF8, 0x72, 0x4E, 0x1F}, make([]byte, 20)...)
			},
		},
		"burst at the very end, no room for a false negative off the end": {
			build: func() []byte {
				return append(make([]byte, 20), 0x72, 0xF8, 0x1F, 0x4E)
			},
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			data := tt.build()
			if !hasSPDIFSync(data) {
				t.Fatalf("test fixture does not actually contain a sync pattern")
			}

			breakSPDIFBursts(data)

			if hasSPDIFSync(data) {
				t.Fatalf("breakSPDIFBursts() left a detectable IEC 61937 preamble in %x", data)
			}
		})
	}
}

func TestBreakSPDIFBursts_LeavesOrdinaryAudioAlmostUnchanged(t *testing.T) {
	t.Parallel()

	// Ordinary samples, vanishingly unlikely to contain the sync
	// pattern by chance: every byte must come back untouched.
	data := make([]byte, 4000)
	for i := range data {
		data[i] = byte(i * 7)
	}
	want := make([]byte, len(data))
	copy(want, data)

	breakSPDIFBursts(data)

	if !bytes.Equal(data, want) {
		t.Fatalf("breakSPDIFBursts() changed ordinary audio with no sync pattern in it")
	}
}

func TestRebuildWAV_BreaksAnSPDIFBurstInTheData(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	// A valid-looking IEC 61937 burst - preamble plus a few payload
	// bytes an AC-3/DTS decoder would go on to read - sitting right
	// where a sender fully controls the samples of a bit-exact
	// 16-bit WAV or FLAC voice note.
	burst := []byte{0x72, 0xF8, 0x1F, 0x4E, 0x01, 0x00, 0x60, 0x01, 0x0B, 0x77}
	data := append(append([]byte{}, burst...), make([]byte, 90)...)
	in := writeTestWAV(t, dir, "in.wav", wavFmtChunk(1, 16, 48000), wavChunk("data", data))

	out := filepath.Join(dir, "out.wav")
	if err := rebuildWAV(in, out, 48000, 1<<20); err != nil {
		t.Fatalf("rebuildWAV() error = %v, want nil", err)
	}

	_, gotData := readRebuiltWAV(t, out)
	if hasSPDIFSync(gotData) {
		t.Fatalf("rebuildWAV() left a detectable IEC 61937 preamble in the output")
	}
}
