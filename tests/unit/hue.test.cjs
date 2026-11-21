// Tests for ui/lib/Hue.js
'use strict';

const { test } = require('node:test');
const assert = require('node:assert');
const { load } = require('./load.cjs');

const Hue = load('lib/Hue.js');

test('rotate spreads a grey (achromatic) base hue of -1 across distinct hues', () => {
  // Qt reports hslHue as -1 for a fully achromatic colour; the bug this
  // guards against clamped every index to the same hue once that -1
  // stayed negative through rotation.
  const hues = [0, 1, 2, 3, 4, 5, 6, 7].map((i) => Hue.rotate(-1, 8, i));
  assert.strictEqual(new Set(hues.map((h) => h.toFixed(6))).size, 8);
  for (const h of hues) {
    assert.ok(h >= 0 && h < 1, `hue ${h} outside [0, 1)`);
  }
});

test('rotate never returns a negative hue for an ordinary base hue either', () => {
  const hues = [0, 1, 2, 3, 4, 5].map((i) => Hue.rotate(0.9, 6, i));
  for (const h of hues) {
    assert.ok(h >= 0 && h < 1, `hue ${h} outside [0, 1)`);
  }
});

test('rotate wraps a negative or out-of-range index the same way a positive one would', () => {
  assert.strictEqual(Hue.rotate(0.2, 8, -1), Hue.rotate(0.2, 8, 7));
  assert.strictEqual(Hue.rotate(0.2, 8, 8), Hue.rotate(0.2, 8, 0));
});

test('rotate with a phase of 0.5 lands exactly halfway between two adjacent steps of phase 0', () => {
  const a = Hue.rotate(0.3, 6, 2, 0);
  const b = Hue.rotate(0.3, 6, 2, 1);
  const halfway = Hue.rotate(0.3, 6, 2, 0.5);
  // halfway sits exactly between a and b, modulo the wheel's own wrap.
  const midpoint = ((a + ((b - a + 1) % 1) / 2) + 1) % 1;
  assert.ok(Math.abs(halfway - midpoint) < 1e-9, `${halfway} is not halfway between ${a} and ${b}`);
});

test('rotate treats a paletteSize below 1 as 1, never dividing by zero', () => {
  const h = Hue.rotate(0.5, 0, 0);
  assert.ok(Number.isFinite(h));
});
