/** Picks files from the input or from a drop anywhere on the page. */
export class Dropzone {
  #zone;
  #input;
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
