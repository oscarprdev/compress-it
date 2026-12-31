import assert from 'node:assert/strict';
import { test } from 'node:test';

import { errorText, formatBytes, savingsChip } from '../src/scripts/format.js';

/** @param {number} size @param {number} output */
const ready = (size, output) => ({ status: 'ready', size, output: { size: output } });

test('a lighter file gets a chip with a minus sign', () => {
  assert.deepEqual(savingsChip(ready(1000, 580)), { label: '−42%', tone: 'smaller' });
});

test('a heavier file gets a chip with a plus sign', () => {
  assert.deepEqual(savingsChip(ready(1000, 1030)), { label: '+3%', tone: 'not-smaller' });
});

test('a file of the same size did not get smaller', () => {
  assert.deepEqual(savingsChip(ready(1000, 1000)), { label: '0%', tone: 'not-smaller' });
});

test('a change that rounds to 0% counts as no reduction', () => {
  assert.deepEqual(savingsChip(ready(1000, 998)), { label: '0%', tone: 'not-smaller' });
  assert.deepEqual(savingsChip(ready(1000, 1002)), { label: '0%', tone: 'not-smaller' });
});

test('there is no chip while there is no output', () => {
  assert.equal(savingsChip({ status: 'working', size: 1000 }), null);
  assert.equal(savingsChip({ status: 'ready', size: 1000 }), null);
  // A file converted before keeps its old output while it compresses again, or after failing.
  assert.equal(savingsChip({ status: 'working', size: 1000, output: { size: 500 } }), null);
  assert.equal(savingsChip({ status: 'error', size: 1000, output: { size: 500 } }), null);
});

test('sizes of 10 units or more have no decimals, so the size line stays short', () => {
  assert.equal(formatBytes(480_933), '470 KB');
  assert.equal(formatBytes(9728), '9.5 KB');
});

test('a size that rounds up to 1,024 moves to the next unit', () => {
  assert.equal(formatBytes(1023), '1,023 B');
  assert.equal(formatBytes(1024), '1 KB');
  assert.equal(formatBytes(1_048_063), '1,023 KB');
  assert.equal(formatBytes(1_048_064), '1 MB');
  assert.equal(formatBytes(1_048_575), '1 MB');
  assert.equal(formatBytes(1_073_741_823), '1 GB');
  // There is no unit after GB.
  assert.equal(formatBytes(1024 ** 4), '1,024 GB');
});

test('only a failed file has an error to show', () => {
  assert.equal(errorText({ status: 'error', error: 'Too big.' }), 'Too big.');
  assert.equal(errorText({ status: 'error' }), 'Couldn’t compress this file. Try again.');
  assert.equal(errorText({ status: 'ready', error: 'Old failure.' }), '');
  assert.equal(errorText({ status: 'working' }), '');
});
