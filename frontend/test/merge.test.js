import assert from 'node:assert/strict';
import { test } from 'node:test';

import { moveFiles } from '../src/scripts/merge.js';

/** A stand-in for FileStore that keeps records in memory. */
function memoryStore(records = [], { failing = false } = {}) {
  const items = new Map(records.map((r) => [r.id, r]));
  return {
    items,
    destroyed: false,
    async all() {
      return [...items.values()];
    },
    async putAll(added) {
      if (failing) throw new Error('quota exceeded');
      for (const r of added) items.set(r.id, r);
    },
    async destroy() {
      this.destroyed = true;
    },
  };
}

test('copies the files over and then removes the old database', async () => {
  const source = memoryStore([{ id: 'a' }, { id: 'b' }]);
  const target = memoryStore([{ id: 'c' }]);

  assert.equal(await moveFiles(source, target), 2);
  assert.deepEqual([...target.items.keys()].sort(), ['a', 'b', 'c']);
  assert.equal(source.destroyed, true);
});

test('keeps the old database when the copy fails', async () => {
  const source = memoryStore([{ id: 'a' }]);
  const target = memoryStore([], { failing: true });

  await assert.rejects(moveFiles(source, target), /quota/);
  assert.equal(source.destroyed, false);
  assert.equal(source.items.size, 1);
});

test('does not overwrite a file that is already there', async () => {
  const source = memoryStore([{ id: 'a', format: 'old' }]);
  const target = memoryStore([{ id: 'a', format: 'new' }]);

  await moveFiles(source, target);
  assert.equal(target.items.get('a').format, 'new');
  assert.equal(source.destroyed, true);
});

test('removes an empty old database', async () => {
  const source = memoryStore();

  assert.equal(await moveFiles(source, memoryStore()), 0);
  assert.equal(source.destroyed, true);
});
