import { errorText, extensionOf, formatBytes, formatChange, plural, savingsChip } from './format.js';
import { backToFront, stackOf, topVersions } from './stack.js';
import { attachTooltip } from './tooltip.js';

/** @typedef {import('./file-store.js').FileRecord} FileRecord */

/**
 * @typedef {Object} GridHandlers
 * @property {(id: string, format: string) => void} onFormat
 * @property {(id: string) => void} onRaise
 * @property {(id: string) => void} onDownload
 * @property {(id: string) => void} onRetry
 * @property {(id: string) => void} onStore
 * @property {(id: string) => void} onRemove
 * @property {() => void} onClear
 */

/**
 * Renders file records as cards, the versions of a file stacked in one grid
 * cell, plus the header summary, the empty state and the item menu. Holds no
 * state besides DOM nodes and the records it was given.
 */
export class GridView {
  #grid;
  #empty;
  #summary;
  #clear;
  #headActions;
  #template;
  #menu;
  #storeItem;
  #storeLabel;
  #separator;
  #menuName;
  #menuKey;
  #menuError;
  #canStore;
  /** @type {Map<string, HTMLElement>} */
  #cards = new Map();
  /** @type {Map<string, HTMLElement>} */
  #stacks = new Map();
  /** @type {Map<string, FileRecord>} */
  #records = new Map();
  /** @type {Map<string, { blob: Blob, url: string }>} */
  #previews = new Map();
  /** @type {GridHandlers | undefined} */
  #handlers;
  /** The card whose menu is open. */
  #menuId = '';
  /** @type {HTMLElement | undefined} */
  #menuOpener;

  /**
   * @param {Document} root
   * @param {{ canStore?: boolean }} [options] canStore adds Save to bucket to the menu of each card.
   */
  constructor(root, { canStore = false } = {}) {
    const find = (/** @type {string} */ selector) => /** @type {HTMLElement} */ (root.querySelector(selector));
    this.#grid = find('[data-grid]');
    this.#empty = find('[data-empty]');
    this.#summary = find('[data-summary]');
    this.#clear = find('[data-clear]');
    this.#headActions = find('[data-head-actions]');
    this.#template = /** @type {HTMLTemplateElement} */ (root.querySelector('[data-card-template]'));
    this.#menu = find('[data-menu]');
    this.#storeItem = /** @type {HTMLButtonElement} */ (find('[data-action="store"]'));
    this.#storeLabel = find('[data-store-label]');
    this.#separator = find('[data-menu-separator]');
    this.#menuName = find('[data-menu-name]');
    this.#menuKey = find('[data-menu-key]');
    this.#menuError = find('[data-menu-error]');
    this.#canStore = canStore;
    this.#storeItem.hidden = !canStore;
    this.#separator.hidden = !canStore;

    this.#grid.addEventListener('change', (e) => {
      const select = /** @type {HTMLElement} */ (e.target);
      if (!(select instanceof HTMLSelectElement)) return;
      const id = this.#idOf(select);
      if (id) this.#handlers?.onFormat(id, select.value);
    });

    this.#grid.addEventListener('click', (e) => {
      const button = /** @type {HTMLElement} */ (e.target).closest('button');
      const id = button && this.#idOf(button);
      if (!button || !id) return;
      if (button.classList.contains('raise')) this.#handlers?.onRaise(id);
      if (button.classList.contains('more')) this.#toggleMenu(id, button);
      if (button.classList.contains('download')) this.#handlers?.onDownload(id);
      if (button.classList.contains('retry')) this.#handlers?.onRetry(id);
    });

    // Right click opens the same menu as the button.
    this.#grid.addEventListener('contextmenu', (e) => {
      const target = /** @type {HTMLElement} */ (e.target);
      const id = this.#idOf(target);
      if (!id || target.closest('select, .behind')) return;
      e.preventDefault();
      const opener = /** @type {HTMLElement} */ (this.#cards.get(id)?.querySelector('.more'));
      this.#openMenu(id, opener, { x: e.clientX, y: e.clientY });
    });

    this.#menu.addEventListener('click', (e) => {
      const item = /** @type {HTMLElement} */ (e.target).closest('button');
      const id = this.#menuId;
      if (!item || item.disabled || !id) return;
      const action = item.dataset.action;
      this.#closeMenu({ restoreFocus: true });
      if (action === 'store') this.#handlers?.onStore(id);
      if (action === 'remove') this.#handlers?.onRemove(id);
    });

    document.addEventListener('pointerdown', (e) => {
      if (this.#menu.hidden) return;
      const target = /** @type {Node} */ (e.target);
      if (this.#menu.contains(target) || this.#menuOpener?.contains(target)) return;
      this.#closeMenu();
    });
    document.addEventListener('keydown', (e) => this.#onKey(e));
    window.addEventListener('resize', () => this.#closeMenu());
    window.addEventListener('scroll', () => this.#closeMenu(), true);

    this.#clear.addEventListener('click', () => this.#handlers?.onClear());
    this.#sync();
  }

  /** @param {GridHandlers} handlers */
  bind(handlers) {
    this.#handlers = handlers;
  }

  /**
   * Creates or updates the card of a record, in the stack of its file.
   * @param {FileRecord} record
   */
  render(record) {
    this.#records.set(record.id, record);
    const stack = this.#stackFor(record);
    let card = this.#cards.get(record.id);
    if (!card) {
      card = /** @type {HTMLElement} */ (
        /** @type {DocumentFragment} */ (this.#template.content.cloneNode(true)).firstElementChild
      );
      card.dataset.id = record.id;
      const behind = /** @type {HTMLElement} */ (card.querySelector('.behind'));
      const tip = /** @type {HTMLElement} */ (behind.querySelector('.tooltip'));
      tip.id = `size-${record.id}`;
      behind.querySelector('.raise')?.setAttribute('aria-describedby', tip.id);
      attachTooltip(behind);
      stack.append(card);
      this.#cards.set(record.id, card);
    }

    const working = record.status === 'working';
    const ready = !!(record.status === 'ready' && record.output);
    card.dataset.state = record.status;

    const $ = (/** @type {string} */ sel) => /** @type {HTMLElement} */ (card.querySelector(sel));

    // The card cuts long lines short, so each one carries its full text as a title.
    $('.name').textContent = record.name;
    $('.name').title = record.name;
    $('.more').setAttribute('aria-label', `Actions for ${record.name}`);

    $('.ext').textContent = extensionOf(ready ? record.outputName ?? record.name : record.name);
    this.#renderPreview(record, /** @type {HTMLImageElement} */ ($('img')));

    const sizes = $('.sizes');
    const saving = $('.saving');
    if (ready && record.output) {
      sizes.textContent = `${formatBytes(record.size)} → ${formatBytes(record.output.size)}`;
      saving.textContent = formatChange(record.size, record.output.size);
    } else {
      sizes.textContent = working ? `${formatBytes(record.size)} · Compressing` : formatBytes(record.size);
      saving.textContent = '';
    }
    $('.meta').title = [sizes.textContent, saving.textContent].filter(Boolean).join(' · ');
    $('.tooltip-body').textContent = $('.meta').title;
    $('.raise').setAttribute('aria-label', `Bring ${record.name} (${(record.format ?? '').toUpperCase()}) to the front`);

    const chip = $('.chip');
    const savings = savingsChip(record);
    chip.hidden = !savings;
    chip.textContent = savings?.label ?? '';
    chip.dataset.tone = savings?.tone ?? '';

    const error = $('.error');
    error.textContent = errorText(record);
    error.title = error.textContent;
    this.#renderNote(record, $('.note'));

    const select = /** @type {HTMLSelectElement} */ ($('.format'));
    const formats = record.formats?.length ? record.formats : [record.format ?? ''];
    const current = Array.from(select.options).map((o) => o.value).join();
    if (current !== formats.join()) {
      select.replaceChildren(...formats.map((f) => new Option(f ? f.toUpperCase() : '…', f)));
    }
    select.value = record.format ?? formats[0];
    select.disabled = working || !record.formats?.length;

    /** @type {HTMLButtonElement} */ ($('.download')).disabled = !ready;
    this.#arrange(stack);
    this.#sync();
    if (this.#menuId === record.id && !this.#menu.hidden) this.#updateMenu();
  }

  /**
   * The grid cell of a file. New ones go in date order, newest first, so a file
   * brought back with Undo returns to where it was.
   * @param {FileRecord} record
   */
  #stackFor(record) {
    const key = stackOf(record);
    let stack = this.#stacks.get(key);
    if (!stack) {
      stack = document.createElement('li');
      stack.className = 'stack';
      const next = [...this.#grid.children].find((el) => this.#versionsIn(el)[0].createdAt < record.createdAt);
      this.#grid.insertBefore(stack, next ?? null);
      this.#stacks.set(key, stack);
    }
    return stack;
  }

  /** @param {Element} stack */
  #versionsIn(stack) {
    return [.../** @type {HTMLCollectionOf<HTMLElement>} */ (stack.children)].map(
      (card) => /** @type {FileRecord} */ (this.#records.get(card.dataset.id ?? '')),
    );
  }

  /**
   * Layers the cards of a stack. Only the top one can be used; the ones behind
   * it just come to the front. The cards stay where they are in the DOM, so
   * moving one doesn't play its entrance again.
   * @param {HTMLElement} stack
   */
  #arrange(stack) {
    const versions = backToFront(this.#versionsIn(stack));
    const cards = versions.map(({ id }) => /** @type {HTMLElement} */ (this.#cards.get(id)));
    const top = cards[cards.length - 1];
    stack.style.setProperty('--layers', String(cards.length));
    cards.forEach((card, layer) => {
      card.style.setProperty('--layer', String(layer));
      for (const el of /** @type {NodeListOf<HTMLElement>} */ (card.querySelectorAll('.tile, .info, .actions'))) {
        el.inert = card !== top;
      }
    });

    // The focused control was just covered, or brought its card here and is about
    // to hide. Focus moves before that, so the tooltip notices and closes.
    const active = document.activeElement;
    if (active && stack.contains(active) && (active.closest('[inert]') || active === top.querySelector('.raise'))) {
      /** @type {HTMLElement} */ (top.querySelector('.more')).focus();
    }
    for (const card of cards) {
      /** @type {HTMLElement} */ (card.querySelector('.behind')).hidden = card === top;
    }
  }

  /** @param {string} id */
  remove(id) {
    if (this.#menuId === id) this.#closeMenu();
    const card = this.#cards.get(id);
    const record = this.#records.get(id);
    if (!card || !record) return;
    card.remove();
    this.#cards.delete(id);
    this.#records.delete(id);
    this.#dropPreview(id);

    const key = stackOf(record);
    const stack = /** @type {HTMLElement} */ (this.#stacks.get(key));
    if (stack.childElementCount) {
      this.#arrange(stack);
    } else {
      stack.remove();
      this.#stacks.delete(key);
    }
    this.#sync();
  }

  clear() {
    for (const id of [...this.#cards.keys()]) this.remove(id);
  }

  /**
   * The line under the page title: how many files, and how much they saved.
   * A stack counts as the version on top, so the totals match the cards in view.
   * @param {FileRecord[]} records
   */
  summarize(records) {
    const files = topVersions(records);
    const saved = files.reduce((sum, r) => {
      if (r.status !== 'ready' || !r.output) return sum;
      return sum + Math.max(0, r.size - r.output.size);
    }, 0);
    const parts = [plural(files.length, { one: '{n} file', other: '{n} files' })];
    if (saved > 0) parts.push(`${formatBytes(saved)} saved`);
    // The empty state speaks for itself: no "0 files" above it.
    this.#summary.textContent = files.length ? parts.join(' · ') : '';
  }

  /**
   * Shows the empty state or the grid. The header actions only show next to
   * the grid; on an empty page the drop area is the one action.
   */
  #sync() {
    const any = this.#cards.size > 0;
    this.#empty.hidden = any;
    this.#grid.hidden = !any;
    this.#headActions.hidden = !any;
  }

  /**
   * What the bucket did with this file. A copy saved in another format doesn't
   * count: the menu offers to save the current one.
   * @param {FileRecord} record
   * @param {HTMLElement} note
   */
  #renderNote(record, note) {
    const bucket = this.#canStore ? record.bucket : undefined;
    if (bucket?.state === 'saving') {
      note.textContent = 'Saving to the bucket…';
    } else if (this.#savedKey(record)) {
      note.textContent = 'In the bucket';
    } else {
      note.textContent = '';
    }
  }

  /** @param {string} id @param {HTMLElement} opener */
  #toggleMenu(id, opener) {
    if (!this.#menu.hidden && this.#menuId === id) this.#closeMenu();
    else this.#openMenu(id, opener);
  }

  /**
   * @param {string} id
   * @param {HTMLElement} opener The card's menu button, focused again when the menu closes.
   * @param {{ x: number, y: number }} [point] Where to open, instead of under the button.
   */
  #openMenu(id, opener, point) {
    this.#closeMenu();
    this.#menuId = id;
    this.#menuOpener = opener;
    opener.setAttribute('aria-expanded', 'true');
    this.#updateMenu();
    this.#menu.hidden = false;

    const { width, height } = this.#menu.getBoundingClientRect();
    const anchor = opener.getBoundingClientRect();
    // Line the menu up with the button's end edge, which is its left edge in right-to-left text.
    const rtl = getComputedStyle(opener).direction === 'rtl';
    let left = point ? point.x : rtl ? anchor.left : anchor.right - width;
    let top = point ? point.y : anchor.bottom + 4;
    if (!point && top + height > innerHeight - 8) top = anchor.top - height - 4;
    left = Math.min(Math.max(8, left), innerWidth - width - 8);
    top = Math.min(Math.max(8, top), innerHeight - height - 8);
    this.#menu.style.left = `${left}px`;
    this.#menu.style.top = `${top}px`;

    this.#menuItems()[0]?.focus();
  }

  /** @param {{ restoreFocus?: boolean }} [options] */
  #closeMenu({ restoreFocus = false } = {}) {
    if (this.#menu.hidden) return;
    this.#menu.hidden = true;
    this.#menuOpener?.setAttribute('aria-expanded', 'false');
    if (restoreFocus) this.#menuOpener?.focus();
    this.#menuId = '';
  }

  /**
   * Where the current format of the file sits in the bucket, '' when it isn't there.
   * @param {FileRecord} record
   */
  #savedKey(record) {
    const bucket = this.#canStore ? record.bucket : undefined;
    if (bucket?.state !== 'saved' || bucket.format !== record.format) return '';
    return bucket.key || record.outputName || record.name;
  }

  /**
   * Fills the menu for the card it is open for: the full file name and error,
   * which the card cuts short, where it sits in the bucket, and the state of
   * Save to bucket.
   */
  #updateMenu() {
    const record = this.#records.get(this.#menuId);
    if (!record) return;
    const key = this.#savedKey(record);
    this.#menuName.textContent = record.name;
    this.#menuKey.textContent = key ? `In the bucket as ${key}` : '';
    this.#menuKey.hidden = !key;
    this.#menuError.textContent = errorText(record);
    this.#menuError.hidden = !this.#menuError.textContent;

    const ready = record.status === 'ready' && !!record.output;
    const saving = record.bucket?.state === 'saving';
    const saved = !!key;
    this.#storeItem.disabled = !ready || saving || saved;
    this.#storeLabel.textContent = saved ? 'Saved to bucket' : saving ? 'Saving…' : 'Save to bucket';
  }

  /** The menu items that can be used right now. */
  #menuItems() {
    return /** @type {HTMLButtonElement[]} */ (
      [...this.#menu.querySelectorAll('button')].filter((b) => !b.hidden && !b.disabled)
    );
  }

  /** @param {KeyboardEvent} e */
  #onKey(e) {
    if (this.#menu.hidden) return;
    if (e.key === 'Escape') {
      e.preventDefault();
      this.#closeMenu({ restoreFocus: true });
    } else if (e.key === 'Tab') {
      this.#closeMenu();
    } else if (['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(e.key)) {
      e.preventDefault();
      const items = this.#menuItems();
      if (!items.length) return;
      const at = items.indexOf(/** @type {HTMLButtonElement} */ (document.activeElement));
      const next =
        e.key === 'Home' ? 0 : e.key === 'End' ? items.length - 1 : (at + (e.key === 'ArrowDown' ? 1 : -1) + items.length) % items.length;
      items[next].focus();
    }
  }

  /**
   * Shows the output if it's an image, or the original while it's not ready.
   * @param {FileRecord} record
   * @param {HTMLImageElement} img
   */
  #renderPreview(record, img) {
    const candidates = [record.output, record.original];
    const blob = candidates.find((b) => b?.type.startsWith('image/'));
    if (!blob) {
      this.#dropPreview(record.id);
      img.hidden = true;
      img.removeAttribute('src');
      return;
    }
    let preview = this.#previews.get(record.id);
    if (preview?.blob !== blob) {
      this.#dropPreview(record.id);
      preview = { blob, url: URL.createObjectURL(blob) };
      this.#previews.set(record.id, preview);
    }
    img.src = preview.url;
    img.hidden = false;
  }

  /** @param {string} id */
  #dropPreview(id) {
    const preview = this.#previews.get(id);
    if (preview) URL.revokeObjectURL(preview.url);
    this.#previews.delete(id);
  }

  /** @param {Element} el */
  #idOf(el) {
    return /** @type {HTMLElement | null} */ (el.closest('.card'))?.dataset.id;
  }
}
