/**
 * Asks the user to confirm something that can't be undone.
 * @typedef {Object} Confirmer
 * @property {(question: { title: string, description: string, action: string }) => Promise<boolean>} ask
 */

/** The confirm dialog, built on a native <dialog>. Implements Confirmer. */
export class ConfirmDialog {
  #dialog;
  #title;
  #text;
  #action;

  /** @param {HTMLDialogElement} dialog The element holding the dialog (data-confirm). */
  constructor(dialog) {
    this.#dialog = dialog;
    this.#title = /** @type {HTMLElement} */ (dialog.querySelector('[data-confirm-title]'));
    this.#text = /** @type {HTMLElement} */ (dialog.querySelector('[data-confirm-text]'));
    this.#action = /** @type {HTMLElement} */ (dialog.querySelector('[data-confirm-action]'));
  }

  /**
   * Resolves true when the user confirms, false on Cancel or Escape.
   * @param {{ title: string, description: string, action: string }} question
   * @returns {Promise<boolean>}
   */
  ask({ title, description, action }) {
    this.#title.textContent = title;
    this.#text.textContent = description;
    this.#action.textContent = action;
    this.#dialog.returnValue = '';
    return new Promise((resolve) => {
      this.#dialog.addEventListener('close', () => resolve(this.#dialog.returnValue === 'confirm'), { once: true });
      this.#dialog.showModal();
    });
  }
}

/** A Confirmer that always says yes, for code that runs without a page. */
export const alwaysYes = /** @type {Confirmer} */ ({ ask: async () => true });
