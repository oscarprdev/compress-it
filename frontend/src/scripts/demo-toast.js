/** @typedef {import('./auth.js').AuthClient} AuthClient */

/** The bottom-right panel that signs in with the shared demo account. */
export class DemoToast {
  #root;

  /**
   * @param {HTMLElement} root The element holding the panel (data-demo).
   * @param {AuthClient} auth
   * @param {() => void} onDone Called once the demo user has a session.
   */
  constructor(root, auth, onDone) {
    this.#root = root;
    const error = this.#el('[data-demo-error]');
    const button = /** @type {HTMLButtonElement} */ (this.#el('[data-demo-try]'));
    const spinner = this.#el('[data-demo-spinner]');

    this.#el('[data-demo-close]').addEventListener('click', () => this.hide());
    button.addEventListener('click', async () => {
      button.disabled = true;
      spinner.hidden = false;
      error.hidden = true;
      try {
        await auth.demoSignIn();
        onDone();
      } catch (err) {
        error.textContent = err instanceof Error ? err.message : String(err);
        error.hidden = false;
      } finally {
        button.disabled = false;
        spinner.hidden = true;
      }
    });
  }

  show() {
    this.#root.hidden = false;
  }

  hide() {
    this.#root.hidden = true;
  }

  /**
   * @param {string} selector
   * @returns {HTMLElement}
   */
  #el(selector) {
    return /** @type {HTMLElement} */ (this.#root.querySelector(selector));
  }
}
