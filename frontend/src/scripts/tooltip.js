/**
 * A tooltip that opens on hover, keyboard focus and tap, stays open while the
 * pointer is over it, and closes with Escape or a press elsewhere.
 * @param {HTMLElement} root Wraps the trigger button and the role="tooltip" element.
 * @param {Document} [doc]
 */
export function attachTooltip(root, doc = document) {
  const trigger = /** @type {HTMLElement} */ (root.querySelector('button'));
  const tip = /** @type {HTMLElement} */ (root.querySelector('[role="tooltip"]'));

  let hovered = false;
  let focused = false;
  // Opened by a click or a tap, so it outlasts the pointer.
  let pinned = false;
  // Closed on purpose: stays closed until it is asked for again.
  let dismissed = false;

  const sync = () => {
    tip.hidden = dismissed || !(hovered || focused || pinned);
  };

  // A tap also enters the element; only the click counts for touch.
  root.addEventListener('pointerenter', (e) => {
    if (/** @type {PointerEvent} */ (e).pointerType === 'touch') return;
    hovered = true;
    dismissed = false;
    sync();
  });
  root.addEventListener('pointerleave', () => {
    hovered = false;
    sync();
  });
  root.addEventListener('focusin', () => {
    focused = true;
    dismissed = false;
    sync();
  });
  root.addEventListener('focusout', (e) => {
    const next = /** @type {FocusEvent} */ (e).relatedTarget;
    if (next && root.contains(/** @type {Node} */ (next))) return;
    focused = false;
    pinned = false;
    sync();
  });
  trigger.addEventListener('click', () => {
    pinned = !pinned;
    dismissed = !pinned;
    sync();
  });
  doc.addEventListener('keydown', (e) => {
    if (/** @type {KeyboardEvent} */ (e).key !== 'Escape' || tip.hidden) return;
    e.preventDefault();
    pinned = false;
    dismissed = true;
    sync();
  });
  // iOS doesn't move focus on a tap elsewhere, so close on the press itself.
  doc.addEventListener('pointerdown', (e) => {
    if (root.contains(/** @type {Node} */ (e.target))) return;
    focused = false;
    pinned = false;
    sync();
  });
}
