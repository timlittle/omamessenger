// Tests for ui/lib/MediaOpen.js
'use strict';

const { test } = require('node:test');
const assert = require('node:assert');
const { load } = require('./load.cjs');

const MediaOpen = load('lib/MediaOpen.js');

test('canOpen allows a message that has never been opened', () => {
  assert.strictEqual(MediaOpen.canOpen(undefined, 1000, 5000), true);
  assert.strictEqual(MediaOpen.canOpen(null, 1000, 5000), true);
});

test('canOpen blocks a second open within the cooldown', () => {
  assert.strictEqual(MediaOpen.canOpen(1000, 1000, 5000), false);
  assert.strictEqual(MediaOpen.canOpen(1000, 4999, 5000), false);
});

test('canOpen allows an open exactly at the cooldown boundary', () => {
  assert.strictEqual(MediaOpen.canOpen(1000, 6000, 5000), true);
});

test('canOpen allows an open once the cooldown has fully passed', () => {
  assert.strictEqual(MediaOpen.canOpen(1000, 20000, 5000), true);
});

test('canOpen never reads a different message, so one cooldown never blocks another', () => {
  // The map MediaController keeps is per message id; this only checks
  // that canOpen's own decision depends solely on the one timestamp it
  // was given, never a wider set of messages.
  assert.strictEqual(MediaOpen.canOpen(undefined, 1000, 5000), true);
  assert.strictEqual(MediaOpen.canOpen(1000, 1000, 5000), false);
});

test('riskyOpensAs names the real type found in the file\'s content', () => {
  assert.strictEqual(MediaOpen.riskyOpensAs('/cache/media/m1.html'), 'Opens as: a web page (.html)');
  assert.strictEqual(MediaOpen.riskyOpensAs('/cache/m2.svg'), 'Opens as: an image that can run scripts (.svg)');
});

test('riskyOpensAs copes with an unknown or missing extension', () => {
  assert.strictEqual(MediaOpen.riskyOpensAs('/cache/m3.bin'), 'Opens as: a file of unknown type (.bin)');
  assert.strictEqual(MediaOpen.riskyOpensAs('/cache.d/m4'), 'Opens as: a file');
});

test('riskySentAs names the sender\'s own claimed file name', () => {
  assert.strictEqual(MediaOpen.riskySentAs('invoice.pdf'), 'Sent as: invoice.pdf');
});

test('riskySentAs copes with no name', () => {
  assert.strictEqual(MediaOpen.riskySentAs(''), 'Sent as: a file with no name');
});

test('riskySentAs middle-truncates a name long enough to fill the dialog\'s visible lines', () => {
  // A security review found a sender's long file name could fill every
  // visible line of the dialog's description, pushing "Opens as: ..."
  // (now shown separately, in the line that is never elided) and the
  // warning sentence off the bottom. riskySentAs now bounds the name
  // itself so the description can never grow that large in the first
  // place, as a second line of defence alongside the dialog's own
  // elide.
  const longName = 'invoice_2026_Q3_final_signed_copy_from_accounting_department_review.pdf';
  const result = MediaOpen.riskySentAs(longName);
  assert.ok(result.length < longName.length + 'Sent as: '.length, `riskySentAs did not shorten a long name: ${result}`);
  assert.ok(result.includes('…'), `riskySentAs did not middle-truncate: ${result}`);
});

test('truncateMiddle keeps a short name unchanged', () => {
  assert.strictEqual(MediaOpen.truncateMiddle('invoice.pdf', 60), 'invoice.pdf');
});

test('truncateMiddle cuts the middle out of a long multi-word name, keeping the head and tail', () => {
  // The review's own attack: a sender's 255-byte, multi-word file name
  // (spaces survive the helper's own cap), long enough on its own to
  // fill the dialog's 8 visible lines.
  const words = ['invoice', 'final', 'signed', 'copy', 'accounting', 'department', 'review', 'archive', 'bundle'];
  const longName = words.join(' ').repeat(4).slice(0, 255) + '.pdf';

  const result = MediaOpen.truncateMiddle(longName, 60);
  assert.strictEqual(result.length, 60);
  assert.ok(result.includes('…'), `truncateMiddle did not insert an ellipsis: ${result}`);
  assert.strictEqual(result.slice(0, 10), longName.slice(0, 10));
  assert.strictEqual(result.slice(-10), longName.slice(-10));
});
