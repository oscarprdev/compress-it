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

/** Talks to the Go server. Only the bytes travel, nothing is stored there. */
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

    /** @type {Record<string, string>} */
    const headers = { 'Content-Type': file.type || 'application/octet-stream' };
    const token = this.#session?.token();
    if (token) headers.Authorization = `Bearer ${token}`;

    let res;
    try {
      res = await fetch(`${this.#baseUrl}/compress?${params}`, { method: 'POST', headers, body: file });
    } catch {
      throw new Error('Can’t reach the server. Is it running?');
    }

    if (res.status === 401 && token) {
      this.#session?.expired();
      throw new Error('Your session ended. Sign in again.');
    }
    if (!res.ok) {
      const body = await res.json().catch(() => null);
      throw new Error(body?.error ?? `Server error (${res.status})`);
    }

    return {
      blob: await res.blob(),
      format: res.headers.get('X-Format') ?? '',
      formats: (res.headers.get('X-Formats') ?? '').split(',').filter(Boolean),
      filename: decodeURIComponent(res.headers.get('X-Filename') ?? name),
    };
  }
}
