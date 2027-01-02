import assert from 'node:assert/strict';
import { afterEach, test } from 'node:test';

import { AuthClient } from '../src/scripts/auth.js';

const realFetch = globalThis.fetch;
afterEach(() => {
  globalThis.fetch = realFetch;
});

/** A client over storage in memory, with every request answered by `answer`. */
function setup(answer, token) {
  const items = new Map(token ? [['compress-it.token', token]] : []);
  const storage = {
    getItem: (key) => items.get(key) ?? null,
    setItem: (key, value) => void items.set(key, value),
    removeItem: (key) => void items.delete(key),
  };
  const calls = [];
  globalThis.fetch = async (url, init) => {
    calls.push({ url, ...init, tokenStillStored: items.size > 0 });
    return answer();
  };
  const auth = new AuthClient({ url: 'https://auth.example.com', appId: 'compress-it' }, storage);
  return { auth, calls };
}

const reply = (status, body = {}, headers = {}) => () =>
  new Response(status === 204 ? null : JSON.stringify(body), { status, headers });
const offline = () => {
  throw new TypeError('offline');
};

test('a refused sign-in stores nothing', async () => {
  for (const [status, code, message] of [
    [401, 'INVALID_EMAIL_OR_PASSWORD', /isn’t right/],
    [403, 'BANNED_USER', /suspended/],
    [429, undefined, /Too many attempts/],
  ]) {
    const { auth } = setup(reply(status, { code }, { 'set-auth-token': 'nope' }));
    await assert.rejects(auth.signIn('a@example.com', 'x'), message);
    assert.equal(auth.token(), '');
  }
});

test('an Auth Manager outage keeps the token', async () => {
  for (const answer of [reply(429), reply(503), offline]) {
    const { auth } = setup(answer, 't');
    await assert.rejects(auth.user());
    assert.equal(auth.token(), 't');
  }
});

test('a sign-out that is not confirmed is reported, and the token still dropped', async () => {
  for (const answer of [reply(200), reply(401), reply(429), reply(502), offline]) {
    const { auth } = setup(answer, 't');
    assert.equal(await auth.signOut(), false);
    assert.equal(auth.token(), '');
  }
});

test('signing out revokes the session through the server', async () => {
  const { auth, calls } = setup(reply(204), 't');
  assert.equal(await auth.signOut(), true);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].url, '/api/session');
  assert.equal(calls[0].method, 'DELETE');
  assert.equal(calls[0].headers.Authorization, 'Bearer t');
  assert.equal(calls[0].tokenStillStored, false);
});

test('signing out when already signed out asks nobody', async () => {
  const { auth, calls } = setup(offline);
  assert.equal(await auth.signOut(), true);
  assert.equal(calls.length, 0);
});

test('signing in keeps the token', async () => {
  const { auth } = setup(reply(200, {}, { 'set-auth-token': 'fresh' }));
  await auth.signIn('a@example.com', 'x');
  assert.equal(auth.token(), 'fresh');
});

test('a second sign-out waits for the first one instead of claiming success', async () => {
  let answer = (/** @type {Response} */ _res) => {};
  const { auth, calls } = setup(() => new Promise((resolve) => (answer = resolve)), 't');
  const first = auth.signOut();
  const second = auth.signOut();
  answer(new Response(null, { status: 502 }));
  assert.deepEqual(await Promise.all([first, second]), [false, false]);
  assert.equal(calls.length, 1);
});
