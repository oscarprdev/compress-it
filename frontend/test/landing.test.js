import assert from 'node:assert/strict';
import { test } from 'node:test';

import { bindSignIn, storageNotice } from '../src/scripts/landing.js';

const button = () => Object.assign(new EventTarget(), { hidden: true });
const click = (node) => node.dispatchEvent(new Event('click'));

test('the sign-in button shows when nobody is signed in and opens the dialog', () => {
  const node = button();
  let opened = 0;
  const messages = [];
  bindSignIn(node, { signedIn: false, open: () => opened++, notify: (m) => messages.push(m) });
  assert.equal(node.hidden, false);
  click(node);
  assert.equal(opened, 1);
  assert.deepEqual(messages, []);
});

test('without a sign-in server it says so instead of opening a dialog', () => {
  const node = button();
  const messages = [];
  bindSignIn(node, { signedIn: false, notify: (m) => messages.push(m) });
  assert.equal(node.hidden, false);
  click(node);
  assert.deepEqual(messages, ['Sign-in isn’t set up on this server.']);
});

test('the sign-in button stays hidden once signed in', () => {
  const node = button();
  node.hidden = false;
  bindSignIn(node, { signedIn: true, notify: () => {} });
  assert.equal(node.hidden, true);
});

test('visitors are told files live in this browser only', () => {
  assert.equal(
    storageNotice({ signedIn: false, canStore: false }),
    'No sign-in? Your files are saved in this browser only. Clear its data and they’re gone, so download the keepers.',
  );
});

test('an admin with a bucket hears about the exception', () => {
  assert.equal(
    storageNotice({ signedIn: true, canStore: true }),
    'Your files are saved in this browser, unless you save one to the bucket.',
  );
});

test('an admin without a bucket is not asked about signing in', () => {
  assert.equal(
    storageNotice({ signedIn: true, canStore: false }),
    'Your files are saved in this browser only. Clear its data and they’re gone, so download the keepers.',
  );
});
