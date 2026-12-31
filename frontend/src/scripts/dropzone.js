/**
 * Picks files from the "Choose files" buttons or from a drop anywhere on the
 * page, which shows a full-page overlay while files are dragged over it.
 */
export class Dropzone {
  #input;
  #overlay;
  #onFiles;
  #depth = 0;

  /**
   * @param {HTMLElement} root Holds the file input and the overlay (data-dropzone).
   * @param {(files: File[]) => void} onFiles
   */
  constructor(root, onFiles) {
    this.#input = /** @type {HTMLInputElement} */ (root.querySelector('[data-file-input]'));
    this.#overlay = /** @type {HTMLElement} */ (root.querySelector('[data-overlay]'));
    this.#onFiles = onFiles;

    for (const button of document.querySelectorAll('[data-choose]')) {
      button.addEventListener('click', () => this.#input.click());
    }

    this.#input.addEventListener('change', () => {
      this.#emit(this.#input.files);
      this.#input.value = '';
    });

    window.addEventListener('dragenter', (e) => {
      if (!this.#hasFiles(e)) return;
      this.#depth++;
      this.#overlay.hidden = false;
    });
    window.addEventListener('dragleave', (e) => {
      if (!this.#hasFiles(e)) return;
      this.#depth = Math.max(0, this.#depth - 1);
      if (this.#depth === 0) this.#overlay.hidden = true;
    });
    window.addEventListener('dragover', (e) => {
      if (this.#hasFiles(e)) e.preventDefault();
    });
    window.addEventListener('drop', (e) => {
      if (!this.#hasFiles(e)) return;
      e.preventDefault();
      this.#depth = 0;
      this.#overlay.hidden = true;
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
