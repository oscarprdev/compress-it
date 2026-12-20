/**
 * What the app uses to tell the user something short. Passed in, so the app
 * doesn't care how it's drawn.
 * @typedef {Object} Notifier
 * @property {(message: string) => void} success
 * @property {(message: string) => void} error
 * @property {(message: string) => void} notice
 */

const VISIBLE_MS = 4000;
const MAX_TOASTS = 3;

/** Toasts at the bottom center of the page. Implements Notifier. */
export class Toaster {
  #root;

  /** @param {HTMLElement} root The element holding the toasts (data-toaster). */
  constructor(root) {
    this.#root = root;
  }

  /** @param {string} message */
  success(message) {
    this.#show(message, 'success');
  }

  /** @param {string} message */
  error(message) {
    this.#show(message, 'error');
  }

  /** @param {string} message */
  notice(message) {
    this.#show(message, 'notice');
  }

  /**
   * @param {string} message
   * @param {'success' | 'error' | 'notice'} kind
   */
  #show(message, kind) {
    const toast = document.createElement('div');
    toast.className = 'toast';
    toast.dataset.kind = kind;
    toast.setAttribute('role', kind === 'error' ? 'alert' : 'status');

    const icon = /** @type {HTMLTemplateElement | null} */ (document.querySelector(`[data-toast-icon="${kind}"]`));
    if (icon) toast.append(icon.content.cloneNode(true));
    const text = document.createElement('span');
    text.textContent = message;
    toast.append(text);

    this.#root.append(toast);
    while (this.#root.children.length > MAX_TOASTS) this.#root.firstElementChild?.remove();

    setTimeout(() => {
      toast.dataset.leaving = '';
      setTimeout(() => toast.remove(), 200);
    }, VISIBLE_MS);
  }
}

/** A Notifier that does nothing, for code that runs without a page. */
export const silent = /** @type {Notifier} */ ({ success() {}, error() {}, notice() {} });
