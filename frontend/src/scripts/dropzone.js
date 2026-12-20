/** Picks files from the input or from a drop anywhere on the page. */
export class Dropzone {
  #zone;
  #input;
  #title;
  #hint;
  #defaultTitle;
  #defaultHint;
  #onFiles;
  #depth = 0;

  /**
   * @param {HTMLElement} zone
   * @param {(files: File[]) => void} onFiles
   */
  constructor(zone, onFiles) {
    this.#zone = zone;
    this.#input = /** @type {HTMLInputElement} */ (zone.querySelector('[data-file-input]'));
    this.#onFiles = onFiles;
    this.#title = /** @type {HTMLElement} */ (zone.querySelector('[data-title]'));
    this.#hint = /** @type {HTMLElement} */ (zone.querySelector('[data-hint]'));
    this.#defaultTitle = this.#title.innerHTML;
    this.#defaultHint = this.#hint.textContent ?? '';

    this.#input.addEventListener('change', () => {
      this.#emit(this.#input.files);
      this.#input.value = '';
    });

    window.addEventListener('dragenter', (e) => {
      if (!this.#hasFiles(e)) return;
      this.#depth++;
      this.#zone.toggleAttribute('data-active', true);
    });
    window.addEventListener('dragleave', (e) => {
      if (!this.#hasFiles(e)) return;
      this.#depth = Math.max(0, this.#depth - 1);
      if (this.#depth === 0) this.#zone.removeAttribute('data-active');
    });
    window.addEventListener('dragover', (e) => {
      if (this.#hasFiles(e)) e.preventDefault();
    });
    window.addEventListener('drop', (e) => {
      if (!this.#hasFiles(e)) return;
      e.preventDefault();
      this.#depth = 0;
      this.#zone.removeAttribute('data-active');
      this.#emit(e.dataTransfer?.files);
    });
  }

  /**
   * Shows how many files are in the grid when it has a limit, and closes the
   * picker once it is full. A drop is still passed on, so the app can say why
   * the files didn't fit.
   * @param {number} count
   * @param {number} limit Infinity for no limit.
   */
  setUsage(count, limit) {
    const limited = Number.isFinite(limit);
    const full = limited && count >= limit;
    this.#zone.toggleAttribute('data-full', full);
    this.#input.disabled = full;
    this.#hint.removeAttribute('data-tone');
    this.#title.innerHTML = full ? 'Demo limit reached' : this.#defaultTitle;
    if (!limited) this.#hint.textContent = this.#defaultHint;
    else if (full) this.#hint.textContent = `${count} of ${limit} files. Remove one to add more.`;
    else this.#hint.textContent = `Demo: ${count} of ${limit} files`;
  }

  /**
   * Replaces the hint with a warning, until the next count.
   * @param {string} message
   */
  warn(message) {
    this.#hint.textContent = message;
    this.#hint.dataset.tone = 'bad';
  }

  /** @param {DragEvent} e */
  #hasFiles(e) {
    return e.dataTransfer?.types.includes('Files') ?? false;
  }

  /** @param {FileList | null | undefined} list */
  #emit(list) {
    const files = Array.from(list ?? []);
    if (files.length) this.#onFiles(files);
  }
}
