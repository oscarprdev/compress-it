/**
 * A button in a toast, such as Undo.
 * @typedef {Object} ToastAction
 * @property {string} label
 * @property {() => void} onClick
 */

/**
 * What the app uses to tell the user something short. Passed in, so the app
 * doesn't care how it's drawn.
 * @typedef {Object} Notifier
 * @property {(message: string) => void} success
 * @property {(message: string) => void} error
 * @property {(message: string, options?: { action?: ToastAction }) => void} notice
 */

const VISIBLE_MS = 4000;
/** Long enough to read the message and reach the button. */
const ACTION_VISIBLE_MS = 8000;
const LEAVE_MS = 150;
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

  /**
   * @param {string} message
   * @param {{ action?: ToastAction }} [options]
   */
  notice(message, { action } = {}) {
    this.#show(message, 'notice', action);
  }

  /**
   * @param {string} message
   * @param {'success' | 'error' | 'notice'} kind
   * @param {ToastAction} [action]
   */
  #show(message, kind, action) {
    const toast = document.createElement('div');
    toast.className = 'toast';
    toast.dataset.kind = kind;
    toast.setAttribute('role', kind === 'error' ? 'alert' : 'status');

    const icon = /** @type {HTMLTemplateElement | null} */ (document.querySelector(`[data-toast-icon="${kind}"]`));
    if (icon) toast.append(icon.content.cloneNode(true));
    const text = document.createElement('span');
    text.className = 'toast-text';
    text.textContent = message;
    toast.append(text);

    const leave = () => {
      clearTimeout(timer);
      toast.dataset.leaving = '';
      setTimeout(() => toast.remove(), LEAVE_MS);
    };

    if (action) {
      const button = document.createElement('button');
      button.type = 'button';
      button.className = 'btn btn-secondary btn-xs';
      button.textContent = action.label;
      button.addEventListener('click', () => {
        leave();
        action.onClick();
      }, { once: true });
      toast.append(button);
    }

    this.#root.append(toast);
    while (this.#root.children.length > MAX_TOASTS) this.#root.firstElementChild?.remove();

    // The clock stops while the pointer or focus is on the toast, so nobody loses it mid-read.
    const visible = action ? ACTION_VISIBLE_MS : VISIBLE_MS;
    let timer = setTimeout(leave, visible);
    const pause = () => clearTimeout(timer);
    const resume = () => {
      if (toast.matches(':hover, :focus-within')) return;
      clearTimeout(timer);
      timer = setTimeout(leave, visible / 2);
    };
    toast.addEventListener('pointerenter', pause);
    toast.addEventListener('focusin', pause);
    toast.addEventListener('pointerleave', resume);
    toast.addEventListener('focusout', () => setTimeout(resume));
  }
}

/** A Notifier that does nothing, for code that runs without a page. */
export const silent = /** @type {Notifier} */ ({ success() {}, error() {}, notice() {} });
