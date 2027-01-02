/** @typedef {import('./auth.js').AuthClient} AuthClient */

/** The admin sign-in form, in a dialog that can be dismissed. */
export class SignInDialog {
  #dialog;
  #form;
  #auth;
  #onDone;
  #onSignOutFailed;

  /**
   * @param {HTMLDialogElement} dialog The element holding the form (data-signin-dialog).
   * @param {AuthClient} auth
   * @param {() => void} onDone Called once there is a session.
   * @param {() => void} onSignOutFailed Called when a dismissed sign-in couldn't be undone.
   */
  constructor(dialog, auth, onDone, onSignOutFailed) {
    this.#dialog = dialog;
    this.#form = /** @type {HTMLFormElement} */ (dialog.querySelector('form'));
    this.#auth = auth;
    this.#onDone = onDone;
    this.#onSignOutFailed = onSignOutFailed;

    this.#form.addEventListener('submit', (e) => {
      e.preventDefault();
      this.#submit();
    });
    this.#el('[data-cancel]').addEventListener('click', () => dialog.close());
    /** @type {HTMLAnchorElement} */ (this.#el('[data-forgot]')).href = auth.forgotPasswordUrl();
  }

  open() {
    this.#form.reset();
    this.#error('');
    this.#dialog.showModal();
  }

  /**
   * @param {string} selector
   * @returns {HTMLElement}
   */
  #el(selector) {
    return /** @type {HTMLElement} */ (this.#dialog.querySelector(selector));
  }

  /** @param {string} message */
  #error(message) {
    const el = this.#el('[data-error]');
    el.textContent = message;
    el.hidden = !message;
  }

  async #submit() {
    const data = new FormData(this.#form);
    const email = String(data.get('email') ?? '').trim();
    const password = String(data.get('password') ?? '');
    if (!email || !password) return this.#error('Enter your email and password.');

    const submit = /** @type {HTMLButtonElement} */ (this.#el('[data-submit]'));
    submit.disabled = true;
    this.#el('[data-spinner]').hidden = false;
    this.#error('');
    try {
      await this.#auth.signIn(email, password);
      // Dismissed while signing in: don't leave a session behind.
      if (!this.#dialog.open) {
        if (!(await this.#auth.signOut())) this.#onSignOutFailed();
        return;
      }
      this.#onDone();
    } catch (err) {
      this.#error(err instanceof Error ? err.message : String(err));
    } finally {
      submit.disabled = false;
      this.#el('[data-spinner]').hidden = true;
    }
  }
}
