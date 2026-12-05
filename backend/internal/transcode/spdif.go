package transcode

// spdif.go breaks any hidden IEC 61937 (S/PDIF) burst out of a WAV's
// own PCM samples before writeWAVBody writes them: see
// docs/decisions.md for why this is needed at all.

import "bytes"

// spdifSyncPatterns are the two 4-byte sequences FFmpeg's WAV demuxer
// (libavformat/spdifdec.c, ff_spdif_probe) looks for anywhere in a
// PCM WAV's own data to decide the samples are really an IEC 61937
// burst - the AC-3/DTS/MPEG-audio preamble words Pa=0xF872 and
// Pb=0x4E1F, as 16-bit little-endian samples, and the same two words
// with each one's own bytes swapped.
var spdifSyncPatterns = [2][4]byte{
	{0x72, 0xF8, 0x1F, 0x4E},
	{0xF8, 0x72, 0x4E, 0x1F},
}

// breakSPDIFBursts scans data for either spdifSyncPattern at every
// byte offset, not only sample-aligned ones, and flips the low bit of
// one byte in each match it finds: inaudible, but enough to make the
// exact 4-byte sequence FFmpeg's probe requires never appear. This
// runs on every WAV this package writes for the shell (the voice-
// note and notification-sound play copies), because a sender who
// controls the PCM samples untouched by a bit-exact re-encode - a
// 16-bit WAV or FLAC voice note, say - could otherwise hide a burst
// that switches Qt's FFmpeg backend to a compressed-audio decoder
// inside the shell (see docs/decisions.md).
func breakSPDIFBursts(data []byte) {
	for i := 0; i+len(spdifSyncPatterns[0]) <= len(data); i++ {
		for _, pat := range spdifSyncPatterns {
			if bytes.Equal(data[i:i+len(pat)], pat[:]) {
				data[i+2] ^= 1
				break
			}
		}
	}
}
