import assert from 'node:assert/strict';
import { test } from 'node:test';

import { App } from '../src/scripts/app.js';
import { topVersions } from '../src/scripts/stack.js';

/** An App over a store in memory, a server that always succeeds and a view that draws nothing. */
function setup(...records) {
  const items = new Map(records.map((r) => [r.id, r]));
  const store = {
    all: async () => [...items.values()].map((r) => ({ ...r })),
    get: async (id) => (items.has(id) ? { ...items.get(id) } : undefined),
    put: async (record) => void items.set(record.id, { ...record }),
  };
  const client = {
    compress: async (_file, _name, format) => ({
      blob: `${format} output`,
      format,
      formats: ['webp', 'avif'],
      filename: `photo.${format}`,
    }),
  };
  const view = { bind() {}, render() {}, summarize() {} };
  const app = new App({ store, client, view });
  return { app, records: () => [...items.values()] };
}

/** Lets the compressions in the queue finish. */
const settle = () => new Promise((resolve) => setImmediate(resolve));

const webp = {
  id: 'a',
  name: 'photo.png',
  size: 1000,
  createdAt: 1,
  original: 'photo',
  status: 'ready',
  format: 'webp',
  output: 'webp output',
};

test('another format is compressed as a version on top and the compressed file is kept', async () => {
  const { app, records } = setup(webp);
  await app.convert('a', 'avif');
  await settle();

  const [kept, version] = records();
  assert.deepEqual(kept, webp);
  assert.equal(version.output, 'avif output');
  assert.equal(version.createdAt, webp.createdAt);
  assert.deepEqual(topVersions(records()), [version]);
});

test('a format the stack already has comes to the top instead of being compressed again', async (t) => {
  t.mock.timers.enable({ apis: ['Date'], now: 1000 });
  const { app, records } = setup(webp);
  await app.convert('a', 'avif');
  await settle();
  t.mock.timers.tick(1);
  await app.convert(records()[1].id, 'webp');

  assert.equal(records().length, 2);
  assert.equal(topVersions(records())[0].id, 'a');
});

test('a file that failed has nothing to keep, so it changes format in place', async () => {
  const { app, records } = setup({ ...webp, status: 'error', output: undefined });
  await app.convert('a', 'avif');
  await settle();

  assert.equal(records().length, 1);
  assert.equal(records()[0].output, 'avif output');
});
