/**
 * @typedef {Object} FileRecord
 * @property {string} id
 * @property {string} name          Original file name.
 * @property {string} type          Original MIME type.
 * @property {number} size          Original size in bytes.
 * @property {number} createdAt
 * @property {Blob} original        Original file, kept so it can be re-encoded later.
 * @property {'working'|'ready'|'error'} status
 * @property {string} [format]      Current output format id.
 * @property {string[]} [formats]   Formats the file can be converted to.
 * @property {Blob} [output]        Compressed file.
 * @property {string} [outputName]
 * @property {string} [error]
 * @property {{ state: 'saving' | 'saved' | 'error', format: string, key?: string, error?: string }} [bucket]
 *   The copy kept in the bucket: which format it was saved in and where.
 */

const DB_NAME = 'compress-it';
const DB_VERSION = 1;
const STORE = 'files';

/** @template T @param {IDBRequest<T>} req @returns {Promise<T>} */
function request(req) {
  return new Promise((resolve, reject) => {
    req.onsuccess = () => resolve(req.result);
    req.onerror = () => reject(req.error);
  });
}

/** Keeps every file in the browser with IndexedDB, nothing leaves the device. */
export class FileStore {
  /** @type {Promise<IDBDatabase> | undefined} */
  #db;

  #open() {
    this.#db ??= new Promise((resolve, reject) => {
      const req = indexedDB.open(DB_NAME, DB_VERSION);
      req.onupgradeneeded = () => {
        req.result.createObjectStore(STORE, { keyPath: 'id' });
      };
      req.onsuccess = () => resolve(req.result);
      req.onerror = () => reject(req.error);
    });
    return this.#db;
  }

  /** @param {IDBTransactionMode} mode */
  async #store(mode) {
    const db = await this.#open();
    return db.transaction(STORE, mode).objectStore(STORE);
  }

  /** @returns {Promise<FileRecord[]>} newest first */
  async all() {
    const records = await request((await this.#store('readonly')).getAll());
    return records.sort((a, b) => b.createdAt - a.createdAt);
  }

  /** @param {string} id @returns {Promise<FileRecord | undefined>} */
  async get(id) {
    return request((await this.#store('readonly')).get(id));
  }

  /** @param {FileRecord} record */
  async put(record) {
    await request((await this.#store('readwrite')).put(record));
    return record;
  }

  /** @param {string} id */
  async delete(id) {
    await request((await this.#store('readwrite')).delete(id));
  }

  async clear() {
    await request((await this.#store('readwrite')).clear());
  }
}
