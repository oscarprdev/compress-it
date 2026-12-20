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

/** The one database from before each user had their own. Also used when the server needs no sign-in. */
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

/**
 * Keeps every file in the browser with IndexedDB, nothing leaves the device.
 * Each signed-in user gets a database of their own, so two accounts sharing a
 * browser never see each other's files.
 */
export class FileStore {
  #name;
  /** @type {Promise<IDBDatabase> | undefined} */
  #db;

  /** @param {string} [name] Database name. */
  constructor(name = DB_NAME) {
    this.#name = name;
  }

  /** @param {string} userId The user's id in Auth Manager. */
  static forUser(userId) {
    return new FileStore(`${DB_NAME}:${userId}`);
  }

  /**
   * Takes in the files saved before each user had their own database, then
   * removes that database. Only runs while this user has no files yet, and
   * the caller decides who it's for: the demo user must not get them.
   */
  async adoptLegacy() {
    if (this.#name === DB_NAME || !indexedDB.databases) return;
    const found = (await indexedDB.databases()).some((db) => db.name === DB_NAME);
    if (!found || (await this.all()).length > 0) return;

    const legacy = new FileStore(DB_NAME);
    for (const record of await legacy.all()) await this.put(record);
    await legacy.#destroy();
  }

  async #destroy() {
    (await this.#open()).close();
    this.#db = undefined;
    await request(indexedDB.deleteDatabase(this.#name));
  }

  #open() {
    this.#db ??= new Promise((resolve, reject) => {
      const req = indexedDB.open(this.#name, DB_VERSION);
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
