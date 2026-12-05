'use strict';

const { test } = require('node:test');
const assert = require('node:assert');
const { load } = require('./load.cjs');

const NotificationThrottle = load('lib/NotificationThrottle.js');

const dndCases = [
  ['never checked (checkedAt 0) is never valid', 0, 10000, 5000, false],
  ['just checked is valid', 1000, 1200, 5000, true],
  ['right at the edge of the window is not valid', 1000, 6000, 5000, false],
  ['just inside the window is valid', 1000, 5999, 5000, true],
  ['well past the window is not valid', 1000, 20000, 5000, false]
];

for (const [name, checkedAt, now, ttlMs, want] of dndCases) {
  test(`isDndCacheValid: ${name}`, () => {
    assert.equal(NotificationThrottle.isDndCacheValid(checkedAt, now, ttlMs), want);
  });
}

const playCases = [
  ['never played (lastPlayedAt 0) can always play', 0, 10000, 1000, true],
  ['just played cannot play again', 1000, 1200, 1000, false],
  ['right at the edge of the window can play', 1000, 2000, 1000, true],
  ['just inside the window cannot play', 1000, 1999, 1000, false],
  ['well past the window can play', 1000, 20000, 1000, true]
];

for (const [name, lastPlayedAt, now, windowMs, want] of playCases) {
  test(`canPlaySound: ${name}`, () => {
    assert.equal(NotificationThrottle.canPlaySound(lastPlayedAt, now, windowMs), want);
  });
}
