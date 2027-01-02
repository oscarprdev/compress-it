/**
 * @typedef {Object} AuthConfig
 * @property {string} url Auth Manager, no trailing slash.
 * @property {string} appId This app's slug there.
 */

/**
 * @typedef {Object} User
 * @property {string} id
 * @property {string} email
 * @property {string} name
 * @property {string} role Role in this app, '' when the user is not a member yet.
 * @property {string[]} permissions What the role grants, '*' meaning everything.
 */

const TOKEN_KEY = 'compress-it.token';

/** Shown when the session couldn't be ended on the server. */
export const SIGN_OUT_FAILED =
  'You’re signed out here, but we couldn’t end your session on the server. It may still be active until it expires.';

const MESSAGES = /** @type {Record<string, string>} */ ({
  INVALID_EMAIL_OR_PASSWORD: 'That email or password isn’t right.',
  EMAIL_NOT_VERIFIED: 'Verify your email first. We sent you a link.',
  BANNED_USER: 'This account has been suspended.',
});

/**
 * What to tell the user about a failed request to Auth Manager.
 * @param {number} status
 * @param {string} [code]
 */
export function authMessage(status, code) {
  if (code && MESSAGES[code]) return MESSAGES[code];
  if (status === 429) return 'Too many attempts. Wait a minute and try again.';
  if (status >= 500) return 'Auth Manager is not answering. Try again in a moment.';
  return 'Something went wrong. Try again.';
}

/**
 * Signs the admin in against Auth Manager (the Better Auth server shared by all
 * the apps) and keeps the bearer token it hands back in localStorage. There is
 * no sign-up here.
 *
 * Keeping it there is an accepted risk: a script injected into the page could
 * read it. See "Accepted risk" in the README before adding any third-party code.
 */
export class AuthClient {
  #config;
  /** @type {Promise<boolean> | undefined} The sign-out under way or last done. */
  #ending;
  #storage;

  /**
   * @param {AuthConfig} config
   * @param {Storage} [storage]
   */
  constructor(config, storage = localStorage) {
    this.#config = config;
    this.#storage = storage;
  }

  /** The token to send with each request, '' when signed out. */
  token() {
    return this.#storage.getItem(TOKEN_KEY) ?? '';
  }

  forget() {
    this.#storage.removeItem(TOKEN_KEY);
  }

  /** Where the user resets a forgotten password. */
  forgotPasswordUrl() {
    return `${this.#config.url}/forgot-password`;
  }

  /**
   * Who is signed in, or null. A token Auth Manager no longer knows is dropped.
   * @returns {Promise<User | null>}
   */
  async user() {
    const token = this.token();
    if (!token) return null;
    const res = await this.#call('GET', '/get-session', undefined, token);
    if (res.status === 401 || res.status === 403) {
      this.forget();
      return null;
    }
    if (!res.ok) throw await this.#failure(res);
    const body = await res.json().catch(() => null);
    if (!body?.user) {
      this.forget();
      return null;
    }
    return {
      id: body.user.id,
      email: body.user.email,
      name: body.user.name,
      role: body.app?.role ?? '',
      permissions: body.app?.permissions ?? [],
    };
  }

  /**
   * @param {string} email
   * @param {string} password
   */
  async signIn(email, password) {
    const res = await this.#call('POST', '/sign-in/email', { email, password });
    if (!res.ok) throw await this.#failure(res);
    const token = res.headers.get('set-auth-token');
    if (!token) throw new Error('Auth Manager didn’t send a session. Try again.');
    this.#storage.setItem(TOKEN_KEY, token);
  }

  /**
   * Drops the token, then has the server end the session.
   * @returns {Promise<boolean>} Whether the session is confirmed to be over.
   */
  signOut() {
    const token = this.token();
    // A second click must not report success while the first is still asking.
    if (!token) return this.#ending ?? Promise.resolve(true);
    this.forget();
    this.#ending = this.#revoke(token);
    return this.#ending;
  }

  /** @param {string} token */
  async #revoke(token) {
    try {
      const res = await fetch('/api/session', { method: 'DELETE', headers: { Authorization: `Bearer ${token}` } });
      return res.status === 204;
    } catch {
      return false;
    }
  }

  /**
   * @param {string} method
   * @param {string} path
   * @param {unknown} [body]
   * @param {string} [bearer]
   */
  async #call(method, path, body, bearer = '') {
    /** @type {Record<string, string>} */
    const headers = { 'x-app-id': this.#config.appId, 'Content-Type': 'application/json' };
    if (bearer) headers.Authorization = `Bearer ${bearer}`;
    try {
      return await fetch(`${this.#config.url}/api/auth${path}`, {
        method,
        headers,
        body: body ? JSON.stringify(body) : undefined,
      });
    } catch {
      throw new Error('Can’t reach Auth Manager. Check your connection and try again.');
    }
  }

  /** @param {Response} res */
  async #failure(res) {
    const body = await res.json().catch(() => ({}));
    return new Error(authMessage(res.status, body?.code));
  }
}
