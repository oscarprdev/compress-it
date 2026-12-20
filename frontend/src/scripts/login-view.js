import { MIN_PASSWORD_LENGTH } from './auth.js';

/** @typedef {import('./auth.js').AuthClient} AuthClient */

/** The sign-in / create-account card. Calls onDone once the user has a session. */
export class LoginView {
  #root;
  #auth;
  #onDone;
  #creating = false;

  /**
   * @param {HTMLElement} root The element holding the card (data-login).
   * @param {AuthClient} auth
   * @param {() => void} onDone
   */
  constructor(root, auth, onDone) {
    this.#root = root;
    this.#auth = auth;
    this.#onDone = onDone;

    const form = this.#el('form');
    form.addEventListener('submit', (e) => {
      e.preventDefault();
      this.#submit(form);
    });
    this.#el('[data-toggle]').addEventListener('click', () => {
      this.#creating = !this.#creating;
      this.#error('');
      this.#render();
    });
    this.#el('[data-back]').addEventListener('click', () => {
      this.#creating = false;
      this.#render();
    });
    /** @type {HTMLAnchorElement} */ (this.#el('[data-forgot]')).href = auth.forgotPasswordUrl();
    this.#render();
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

  /** @param {string} message */
  #error(message) {
    const el = this.#el('[data-error]');
    el.textContent = message;
    el.hidden = !message;
  }

  #render() {
    const creating = this.#creating;
    this.#el('[data-title]').textContent = creating ? 'Create an account' : 'Sign in';
    this.#el('[data-name]').hidden = !creating;
    this.#el('[data-forgot]').hidden = creating;
    this.#el('[data-toggle]').textContent = creating ? 'I already have an account' : 'Create an account';
    this.#el('[data-submit-label]').textContent = creating ? 'Create account' : 'Sign in';
    this.#el('[data-intro]').textContent = creating
      ? 'Create an account to start compressing.'
      : 'Sign in to compress and convert your files.';
    this.#el('[data-password]').setAttribute('autocomplete', creating ? 'new-password' : 'current-password');
    this.#el('[data-form]').hidden = false;
    this.#el('[data-sent]').hidden = true;
  }

  /** @param {HTMLFormElement} form */
  async #submit(form) {
    const data = new FormData(form);
    const email = String(data.get('email') ?? '').trim();
    const password = String(data.get('password') ?? '');
    if (!email || !password) return this.#error('Enter your email and password.');
    if (this.#creating && password.length < MIN_PASSWORD_LENGTH) {
      return this.#error(`Use at least ${MIN_PASSWORD_LENGTH} characters for the password.`);
    }

    const submit = /** @type {HTMLButtonElement} */ (this.#el('[data-submit]'));
    submit.disabled = true;
    this.#el('[data-spinner]').hidden = false;
    this.#error('');
    try {
      if (this.#creating) {
        const name = String(data.get('name') ?? '').trim() || email.split('@')[0];
        if (await this.#auth.signUp(name, email, password)) return this.#onDone();
        this.#el('[data-form]').hidden = true;
        this.#el('[data-sent]').hidden = false;
      } else {
        await this.#auth.signIn(email, password);
        this.#onDone();
      }
    } catch (err) {
      this.#error(err instanceof Error ? err.message : String(err));
    } finally {
      submit.disabled = false;
      this.#el('[data-spinner]').hidden = true;
    }
  }
}
