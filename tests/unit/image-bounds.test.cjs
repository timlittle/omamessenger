// Tests for ui/lib/ImageBounds.js
'use strict';

const { test } = require('node:test');
const assert = require('node:assert');
const { load } = require('./load.cjs');

const ImageBounds = load('lib/ImageBounds.js');

test('fits a known, extreme aspect ratio inside the box instead of covering it', () => {
  // The decode-bomb shape from the security review: a 1x1024 thumbnail
  // asked to fill a 320x400 bubble. Qt's own PreserveAspectFit/Crop
  // scaling covers a box by scaling to the image's longer side, which
  // for this shape means a sourceSize of 320x400 would make Qt decode
  // around 320x327680 (105 megapixels). Passing the real dimensions in
  // keeps the result inside the box on both sides.
  const got = ImageBounds.boundedSourceSize(320, 400, 1, 1024);

  assert.ok(got.width <= 320, `width ${got.width} exceeds the box`);
  assert.ok(got.height <= 400, `height ${got.height} exceeds the box`);
  assert.deepEqual(got, { width: 1, height: 400 });
});

test('never upscales a media smaller than its box', () => {
  const got = ImageBounds.boundedSourceSize(320, 400, 100, 100);

  assert.deepEqual(got, { width: 100, height: 100 });
});

test('scales a normal, wider-than-box photo down to fit, preserving aspect', () => {
  const got = ImageBounds.boundedSourceSize(320, 400, 2000, 1000);

  assert.deepEqual(got, { width: 320, height: 160 });
});

test('scales a normal, taller-than-box photo down to fit, preserving aspect', () => {
  const got = ImageBounds.boundedSourceSize(320, 400, 1000, 2000);

  assert.deepEqual(got, { width: 200, height: 400 });
});

test('falls back to the box itself when the media has no known dimensions', () => {
  assert.deepEqual(ImageBounds.boundedSourceSize(320, 400, 0, 0), { width: 320, height: 400 });
  assert.deepEqual(ImageBounds.boundedSourceSize(320, 400, undefined, undefined), { width: 320, height: 400 });
  assert.deepEqual(ImageBounds.boundedSourceSize(320, 400, -1, 50), { width: 320, height: 400 });
});

// A WhatsApp photo declaring width 400 and height 0 (omitempty drops a
// zero field, so the UI sees it as undefined) makes a caller's own
// aspect ratio NaN, which can reach here as the box itself, not just
// as a media dimension: a differential review found this collapses
// Math.max(1, NaN) to NaN and loses the decode cap entirely. Every
// dimension this function takes - box or claimed media size - must be
// sanitised the same way, whichever one carries the bad value.
test('never returns a non-finite or non-positive size for any non-finite, missing or non-positive input', () => {
  const bad = [0, undefined, NaN, Infinity, -Infinity, -1, -400];

  for (const value of bad) {
    const boxWidthBad = ImageBounds.boundedSourceSize(value, 400, 100, 100);
    assertFiniteBoundedBox(boxWidthBad);

    const boxHeightBad = ImageBounds.boundedSourceSize(320, value, 100, 100);
    assertFiniteBoundedBox(boxHeightBad);

    const mediaWidthBad = ImageBounds.boundedSourceSize(320, 400, value, 100);
    assertFiniteBoundedBox(mediaWidthBad, 320, 400);

    const mediaHeightBad = ImageBounds.boundedSourceSize(320, 400, 100, value);
    assertFiniteBoundedBox(mediaHeightBad, 320, 400);
  }

  // A huge, but finite and positive, claimed size must still scale down
  // to fit inside the box rather than overflow it.
  const huge = ImageBounds.boundedSourceSize(320, 400, 1e12, 1e12);
  assertFiniteBoundedBox(huge, 320, 400);
});

// assertFiniteBoundedBox checks a boundedSourceSize result is always a
// finite, positive size that never exceeds the given cap (the box
// itself, by default 320x400, matching the call sites above).
function assertFiniteBoundedBox(got, capWidth = 320, capHeight = 400) {
  assert.ok(Number.isFinite(got.width) && got.width > 0, `width ${got.width} is not finite and positive`);
  assert.ok(Number.isFinite(got.height) && got.height > 0, `height ${got.height} is not finite and positive`);
  assert.ok(got.width <= capWidth, `width ${got.width} exceeds the cap ${capWidth}`);
  assert.ok(got.height <= capHeight, `height ${got.height} exceeds the cap ${capHeight}`);
}

test('never returns less than one pixel on either side', () => {
  const got = ImageBounds.boundedSourceSize(320, 400, 1, 100000);

  assert.ok(got.width >= 1 && got.height >= 1, `got ${JSON.stringify(got)}, want at least 1x1`);
});

test('floors a box with no size of its own to 1x1 rather than 0x0', () => {
  assert.deepEqual(ImageBounds.boundedSourceSize(0, 0, 100, 100), { width: 1, height: 1 });
});

test('a deliberately broken expectation is caught', () => {
  const got = ImageBounds.boundedSourceSize(320, 400, 1, 1024);

  assert.notDeepEqual(got, { width: 320, height: 400 });
});

// verifiedDimensions: a differential review found every caller above
// fed boundedSourceSize a message's own claimed media.width/height,
// which a sender fully controls and need not match what the actual
// file decodes to - a lying claim produces the same decode-bomb shape
// these tests already cover, just reached a different way. The fix is
// never reading that claim for sizing a decode: once the full file is
// fetched, MediaController records the helper's own verified size as
// verifiedWidth/verifiedHeight (fields the message protocol never
// sends, so they cannot collide with mediaIdentityChanged's own use
// of width/height to tell one attachment from another - see
// ui/lib/Timeline.js); before that, only the thumbnail's own verified
// thumbWidth/thumbHeight, never the claim, is safe to use.

test('verifiedDimensions reads the full file size once it is fetched', () => {
  const media = { width: 400, height: 300, verifiedWidth: 390, verifiedHeight: 290, thumbWidth: 40, thumbHeight: 30 };

  assert.deepEqual(ImageBounds.verifiedDimensions(media, true), { width: 390, height: 290 });
});

test('verifiedDimensions reads the thumbnail size before the full file is fetched', () => {
  const media = { width: 400, height: 300, verifiedWidth: 390, verifiedHeight: 290, thumbWidth: 40, thumbHeight: 30 };

  assert.deepEqual(ImageBounds.verifiedDimensions(media, false), { width: 40, height: 30 });
});

test('verifiedDimensions never falls back to a claimed size nothing has verified yet', () => {
  // No verifiedWidth/verifiedHeight or thumbWidth/thumbHeight at all:
  // a message with no thumbnail, or whose full file has not been
  // fetched yet. width/height must never be read here - they are the
  // sender's own claim for as long as the message exists - so this
  // must report unknown (0, 0), which boundedSourceSize already
  // treats as "use the box", not the claim.
  const media = { width: 100000, height: 1 };

  assert.deepEqual(ImageBounds.verifiedDimensions(media, true), { width: 0, height: 0 });
  assert.deepEqual(ImageBounds.verifiedDimensions(media, false), { width: 0, height: 0 });
});

test('verifiedDimensions and boundedSourceSize together stop a lying video claim sizing an AnimatedImage decode', () => {
  // The exact shape a security review found: a video the sending
  // service marked to play back like a silent "GIF" claims 2000000x1,
  // and nothing before media.fetch answered ever reported the file's
  // own real size for InlineVideo's or FullVideoPlayer's AnimatedImage
  // to use instead. Before media.fetch answers (no verifiedWidth/
  // verifiedHeight yet), this must fall back to the box, never the
  // claim; once it answers with the real 2x2 canvas, this must use
  // that, never the claim either.
  const lyingVideo = { width: 2000000, height: 1 };

  const beforeFetch = ImageBounds.verifiedDimensions(lyingVideo, true);
  const beforeBounded = ImageBounds.boundedSourceSize(1400, 860, beforeFetch.width, beforeFetch.height);
  assert.deepEqual(beforeBounded, { width: 1400, height: 860 });

  const afterFetch = { ...lyingVideo, verifiedWidth: 2, verifiedHeight: 2 };
  const afterBounded = ImageBounds.boundedSourceSize(1400, 860, ImageBounds.verifiedDimensions(afterFetch, true).width, ImageBounds.verifiedDimensions(afterFetch, true).height);
  assert.deepEqual(afterBounded, { width: 2, height: 2 });
});

test('verifiedDimensions reports unknown for no media at all', () => {
  assert.deepEqual(ImageBounds.verifiedDimensions(null, true), { width: 0, height: 0 });
  assert.deepEqual(ImageBounds.verifiedDimensions(undefined, false), { width: 0, height: 0 });
});

test('verifiedDimensions never falls back to the thumbnail size once the full file is shown but not yet verified', () => {
  // haveFile true asks for the full-file stage's own verified size.
  // Without an explicit verifiedWidth/verifiedHeight, this must report
  // unknown (0, 0) - never fall back to the thumbnail's own verified
  // size, which describes a different, smaller decode of the same
  // attachment, and never to width/height, the sender's claim.
  const media = { width: 400, height: 300, thumbWidth: 40, thumbHeight: 30 };

  assert.deepEqual(ImageBounds.verifiedDimensions(media, true), { width: 0, height: 0 });
});
