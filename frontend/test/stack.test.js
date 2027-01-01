import assert from 'node:assert/strict';
import { test } from 'node:test';

import { backToFront, topVersions } from '../src/scripts/stack.js';

const original = { id: 'a' };
const webp = { id: 'b', stack: 'a', raisedAt: 1 };
const avif = { id: 'c', stack: 'a', raisedAt: 2 };

test('the version raised last is at the front, the untouched original at the back', () => {
  assert.deepEqual(backToFront([avif, original, webp]), [original, webp, avif]);
  const raised = { ...original, raisedAt: 3 };
  assert.deepEqual(backToFront([avif, raised, webp]), [webp, avif, raised]);
});

test('a file counts once, as the version on top, however many formats it has', () => {
  const other = { id: 'd' };
  assert.deepEqual(topVersions([other, original, avif, webp]), [other, avif]);
});

test('the other versions stay together when the original is removed', () => {
  assert.deepEqual(topVersions([webp, avif]), [avif]);
});
