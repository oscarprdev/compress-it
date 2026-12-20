import { extensionOf, formatBytes, savedPercent } from './format.js';

/** @typedef {import('./file-store.js').FileRecord} FileRecord */

/**
 * @typedef {Object} GridHandlers
 * @property {(id: string, format: string) => void} onFormat
 * @property {(id: string) => void} onDownload
 * @property {(id: string) => void} onRetry
 * @property {(id: string) => void} onStore
 * @property {(id: string) => void} onRemove
 * @property {() => void} onClear
 */

/** Renders file records as cards. Holds no state besides DOM nodes. */
export class GridView {
  #section;
  #grid;
  #summary;
  #template;
  /** @type {Map<string, HTMLElement>} */
  #cards = new Map();
  /** @type {Map<string, { blob: Blob, url: string }>} */
  #previews = new Map();
  /** @type {GridHandlers | undefined} */
  #handlers;
  #canStore;

  /**
   * @param {Document} root
   * @param {{ canStore?: boolean }} [options] canStore shows the save-to-bucket button on each card.
   */
  constructor(root, { canStore = false } = {}) {
    this.#canStore = canStore;
    this.#section = /** @type {HTMLElement} */ (root.querySelector('[data-files]'));
    this.#grid = /** @type {HTMLElement} */ (root.querySelector('[data-grid]'));
    this.#summary = /** @type {HTMLElement} */ (root.querySelector('[data-summary]'));
    this.#template = /** @type {HTMLTemplateElement} */ (root.querySelector('[data-card-template]'));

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
      if (button.classList.contains('download')) this.#handlers?.onDownload(id);
      if (button.classList.contains('retry')) this.#handlers?.onRetry(id);
      if (button.classList.contains('store')) this.#handlers?.onStore(id);
      if (button.classList.contains('remove')) this.#handlers?.onRemove(id);
    });

    root.querySelector('[data-clear]')?.addEventListener('click', () => this.#handlers?.onClear());
  }

  /** @param {GridHandlers} handlers */
  bind(handlers) {
    this.#handlers = handlers;
  }

  /**
   * Creates or updates the card of a record.
   * @param {FileRecord} record
   * @param {{ prepend?: boolean }} [options]
   */
  render(record, { prepend = false } = {}) {
    let card = this.#cards.get(record.id);
    if (!card) {
      card = /** @type {HTMLElement} */ (
        /** @type {DocumentFragment} */ (this.#template.content.cloneNode(true)).firstElementChild
      );
      card.dataset.id = record.id;
      this.#cards.set(record.id, card);
      if (prepend) this.#grid.prepend(card);
      else this.#grid.append(card);
    }

    const working = record.status === 'working';
    const ready = record.status === 'ready' && record.output;
    card.dataset.state = record.status;

    const $ = (/** @type {string} */ sel) => /** @type {HTMLElement} */ (card.querySelector(sel));

    const name = $('.name');
    name.textContent = record.name;
    name.title = record.name;

    $('.ext').textContent = extensionOf(ready ? record.outputName ?? record.name : record.name);
    this.#renderPreview(record, /** @type {HTMLImageElement} */ ($('img')));

    const sizes = $('.sizes');
    const saving = $('.saving');
    if (ready && record.output) {
      sizes.textContent = `${formatBytes(record.size)} → ${formatBytes(record.output.size)}`;
      const percent = savedPercent(record.size, record.output.size);
      saving.textContent = percent > 0 ? `−${percent}%` : percent < 0 ? `+${-percent}%` : '0%';
      saving.dataset.tone = percent > 0 ? 'good' : percent < 0 ? 'bad' : '';
    } else {
      sizes.textContent = working ? `${formatBytes(record.size)} · compressing…` : formatBytes(record.size);
      saving.textContent = '';
    }

    $('.error').textContent = record.status === 'error' ? record.error ?? 'Something went wrong' : '';

    const select = /** @type {HTMLSelectElement} */ ($('.format'));
    const formats = record.formats?.length ? record.formats : [record.format ?? ''];
    const current = Array.from(select.options).map((o) => o.value).join();
    if (current !== formats.join()) {
      select.replaceChildren(
        ...formats.map((f) => new Option(f ? f.toUpperCase() : '…', f)),
      );
    }
    select.value = record.format ?? formats[0];
    select.disabled = working || !record.formats?.length;

    /** @type {HTMLButtonElement} */ ($('.download')).disabled = !ready;
    this.#renderBucket(record, !!ready, card);
    this.#section.hidden = false;
  }

  /**
   * The save-to-bucket button and the note under the file's size. A copy saved
   * in another format doesn't count: the button offers to save the current one.
   * @param {FileRecord} record
   * @param {boolean} ready
   * @param {HTMLElement} card
   */
  #renderBucket(record, ready, card) {
    const button = /** @type {HTMLButtonElement} */ (card.querySelector('.store'));
    const note = /** @type {HTMLElement} */ (card.querySelector('.note'));
    button.hidden = !this.#canStore;

    const bucket = this.#canStore ? record.bucket : undefined;
    const isSaving = bucket?.state === 'saving';
    const isSaved = bucket?.state === 'saved' && bucket.format === record.format;

    button.disabled = !ready || isSaving || isSaved;
    button.dataset.state = isSaved ? 'saved' : isSaving ? 'saving' : '';
    const label = isSaved ? 'Saved to bucket' : isSaving ? 'Saving to bucket…' : 'Save to bucket';
    button.title = label;
    button.setAttribute('aria-label', label);

    if (isSaving) note.textContent = 'Saving to the bucket…';
    else if (isSaved) note.textContent = `Saved as ${bucket?.key}`;
    else if (bucket?.state === 'error') note.textContent = bucket.error ?? 'Could not save to the bucket';
    else note.textContent = '';
    note.dataset.tone = isSaved ? 'good' : bucket?.state === 'error' ? 'bad' : '';
  }

  /** @param {string} id */
  remove(id) {
    this.#cards.get(id)?.remove();
    this.#cards.delete(id);
    this.#dropPreview(id);
    if (this.#cards.size === 0) this.#section.hidden = true;
  }

  clear() {
    for (const id of [...this.#cards.keys()]) this.remove(id);
  }

  /** @param {FileRecord[]} records */
  summarize(records) {
    const saved = records.reduce((sum, r) => {
      if (r.status !== 'ready' || !r.output) return sum;
      return sum + Math.max(0, r.size - r.output.size);
    }, 0);
    const count = `${records.length} file${records.length === 1 ? '' : 's'}`;
    this.#summary.innerHTML = '';
    this.#summary.append(count);
    if (saved > 0) {
      const b = document.createElement('b');
      b.textContent = formatBytes(saved);
      this.#summary.append(' · ', b, ' saved');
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
