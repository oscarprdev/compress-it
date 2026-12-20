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

export const MIN_PASSWORD_LENGTH = 8;

const TOKEN_KEY = 'compress-it.token';

const MESSAGES = /** @type {Record<string, string>} */ ({
  INVALID_EMAIL_OR_PASSWORD: 'That email or password isn’t right.',
  EMAIL_NOT_VERIFIED: 'Verify your email first. We sent you a link.',
  USER_ALREADY_EXISTS: 'There is already an account with that email. Try signing in.',
  PASSWORD_TOO_SHORT: `Use at least ${MIN_PASSWORD_LENGTH} characters for the password.`,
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
 * Signs users in against Auth Manager (the Better Auth server shared by all
 * the apps) and keeps the bearer token it hands back in localStorage.
 */
export class AuthClient {
  #config;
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
   * Creates the account. Resolves true when the user is signed in already,
   * false when they must verify their email first.
   * @param {string} name
   * @param {string} email
   * @param {string} password
   */
  async signUp(name, email, password) {
    const res = await this.#call('POST', '/sign-up/email', {
      name,
      email,
      password,
      callbackURL: window.location.origin,
    });
    if (!res.ok) throw await this.#failure(res);
    const token = res.headers.get('set-auth-token');
    if (!token) return false;
    this.#storage.setItem(TOKEN_KEY, token);
    return true;
  }

  /**
   * Signs in as the shared demo user. The backend holds its password and
   * hands back a token.
   */
  async demoSignIn() {
    let res;
    try {
      res = await fetch('/api/demo-login', { method: 'POST' });
    } catch {
      throw new Error('Can’t reach the server. Check your connection and try again.');
    }
    const body = await res.json().catch(() => ({}));
    if (!res.ok || !body.token) throw new Error(body.error ?? 'Couldn’t open the demo. Try again in a moment.');
    this.#storage.setItem(TOKEN_KEY, body.token);
  }

  async signOut() {
    const token = this.token();
    this.forget();
    if (token) await this.#call('POST', '/sign-out', {}, token).catch(() => undefined);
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
