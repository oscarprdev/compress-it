import assert from 'node:assert/strict';
import { test } from 'node:test';

import { attachTooltip } from '../src/scripts/tooltip.js';

/** An event with the extra fields the tooltip reads. */
function event(type, { target, ...fields } = {}) {
  const e = Object.assign(new Event(type, { cancelable: true }), fields);
  if (target) Object.defineProperty(e, 'target', { value: target });
  return e;
}

/** Stand-ins for the wrapper, the info button, the bubble and the document. */
function setup() {
  const trigger = new EventTarget();
  const tip = { hidden: true };
  const root = Object.assign(new EventTarget(), {
    querySelector: (selector) => (selector === '[role="tooltip"]' ? tip : trigger),
    contains: (node) => node === root || node === trigger || node === tip,
  });
  const doc = new EventTarget();
  attachTooltip(root, doc);
  const fire = (node, type, fields) => {
    const e = event(type, fields);
    node.dispatchEvent(e);
    return e;
  };
  return { root, trigger, tip, doc, fire };
}

test('shows on mouse hover and hides when the pointer leaves', () => {
  const { root, tip, fire } = setup();
  fire(root, 'pointerenter', { pointerType: 'mouse' });
  assert.equal(tip.hidden, false);
  fire(root, 'pointerleave', { pointerType: 'mouse' });
  assert.equal(tip.hidden, true);
});

test('shows on keyboard focus and hides when focus leaves', () => {
  const { root, tip, fire } = setup();
  fire(root, 'focusin');
  assert.equal(tip.hidden, false);
  fire(root, 'focusout', { relatedTarget: null });
  assert.equal(tip.hidden, true);
});

test('a tap opens it, even when the tap also focuses, and a second tap closes it', () => {
  const { root, trigger, tip, fire } = setup();
  fire(root, 'pointerenter', { pointerType: 'touch' });
  assert.equal(tip.hidden, true);
  fire(root, 'focusin');
  fire(trigger, 'click');
  fire(root, 'pointerleave', { pointerType: 'touch' });
  assert.equal(tip.hidden, false);
  fire(trigger, 'click');
  assert.equal(tip.hidden, true);
});

test('Escape dismisses it until it is asked for again', () => {
  const { root, doc, tip, fire } = setup();
  fire(root, 'pointerenter', { pointerType: 'mouse' });
  const escape = fire(doc, 'keydown', { key: 'Escape' });
  assert.equal(tip.hidden, true);
  assert.equal(escape.defaultPrevented, true);
  fire(root, 'pointerleave', { pointerType: 'mouse' });
  fire(root, 'pointerenter', { pointerType: 'mouse' });
  assert.equal(tip.hidden, false);
});

test('Escape is left alone while it is closed', () => {
  const { doc, fire } = setup();
  assert.equal(fire(doc, 'keydown', { key: 'Escape' }).defaultPrevented, false);
});

test('a press outside closes it, a press inside does not', () => {
  const { trigger, doc, tip, fire } = setup();
  fire(trigger, 'click');
  fire(doc, 'pointerdown', { target: tip });
  assert.equal(tip.hidden, false);
  fire(doc, 'pointerdown');
  assert.equal(tip.hidden, true);
});
