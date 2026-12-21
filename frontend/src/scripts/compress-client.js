/**
 * @typedef {Object} CompressResult
 * @property {Blob} blob
 * @property {string} format
 * @property {string[]} formats
 * @property {string} filename
 */

/**
 * How requests prove who is calling. Without it the server must be open.
 * @typedef {Object} Session
 * @property {() => string} token The bearer token, '' when signed out.
 * @property {() => void} expired Called when the server rejects the token.
 */

/** Talks to the Go server. Compressing keeps nothing there. Saving to the bucket is the one thing that does. */
export class CompressClient {
  #baseUrl;
  #session;

  /**
   * @param {string} [baseUrl]
   * @param {Session} [session]
   */
  constructor(baseUrl = '/api', session) {
    this.#baseUrl = baseUrl;
    this.#session = session;
  }

  /**
   * @param {Blob} file
   * @param {string} name
   * @param {string} [format] Output format id. Empty lets the server choose.
   * @returns {Promise<CompressResult>}
   */
  async compress(file, name, format) {
    const params = new URLSearchParams({ name });
    if (format) params.set('format', format);

    const res = await this.#send(`/compress?${params}`, 'POST', file);
    return {
      blob: await res.blob(),
      format: res.headers.get('X-Format') ?? '',
      formats: (res.headers.get('X-Formats') ?? '').split(',').filter(Boolean),
      filename: decodeURIComponent(res.headers.get('X-Filename') ?? name),
    };
  }

  /**
   * Saves a compressed file in the bucket. The server only allows it for users
   * whose role has the bucket:store permission, and never overwrites a file.
   * @param {Blob} file
   * @param {string} name
   * @returns {Promise<string>} The key the file got in the bucket.
   */
  async store(file, name) {
    const res = await this.#send(`/store?${new URLSearchParams({ name })}`, 'PUT', file);
    const body = await res.json().catch(() => null);
    return body?.key ?? name;
  }

  /**
   * Sends a file with the user's token and turns failures into readable errors.
   * @param {string} path
   * @param {'POST' | 'PUT'} method
   * @param {Blob} file
   */
  async #send(path, method, file) {
    /** @type {Record<string, string>} */
    const headers = { 'Content-Type': file.type || 'application/octet-stream' };
    const token = this.#session?.token();
    if (token) headers.Authorization = `Bearer ${token}`;

    let res;
    try {
      res = await fetch(`${this.#baseUrl}${path}`, { method, headers, body: file });
    } catch {
      throw new Error('Can’t reach the server. Check your connection and try again.');
    }

    if (res.status === 401 && token) {
      this.#session?.expired();
      throw new Error('Your session ended. Sign in again.');
    }
    if (!res.ok) {
      const body = await res.json().catch(() => null);
      throw new Error(body?.error ?? `The server couldn’t finish that (error ${res.status}). Try again.`);
    }
    return res;
  }
}
