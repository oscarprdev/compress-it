/**
 * @typedef {Object} CompressResult
 * @property {Blob} blob
 * @property {string} format
 * @property {string[]} formats
 * @property {string} filename
 */

/** Talks to the Go server. Only the bytes travel, nothing is stored there. */
export class CompressClient {
  #baseUrl;

  /** @param {string} [baseUrl] */
  constructor(baseUrl = '/api') {
    this.#baseUrl = baseUrl;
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

    let res;
    try {
      res = await fetch(`${this.#baseUrl}/compress?${params}`, {
        method: 'POST',
        headers: { 'Content-Type': file.type || 'application/octet-stream' },
        body: file,
      });
    } catch {
      throw new Error('Can’t reach the server. Is it running?');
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
