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
 * @property {{ state: 'saving' | 'saved', format: string, key?: string }} [bucket]
 *   The copy kept in the bucket: which format it was saved in and where.
 * @property {string} [stack]       Id of the file this is another version of.
 * @property {number} [raisedAt]    When it last came to the top of its stack.
 */

import { moveFiles } from './merge.js';

/** One database for this browser, whoever is signed in. */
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
 * Keeps every file in the browser with IndexedDB. Signing in or out changes
 * nothing here.
 */
export class FileStore {
  #name;
  /** @type {Promise<IDBDatabase> | undefined} */
  #db;

  /** @param {string} [name] Database name. */
  constructor(name = DB_NAME) {
    this.#name = name;
  }

  /** Removes the whole database. */
  async destroy() {
    (await this.#open()).close();
    this.#db = undefined;
    await new Promise((resolve, reject) => {
      const req = indexedDB.deleteDatabase(this.#name);
      req.onsuccess = () => resolve(undefined);
      req.onerror = () => reject(req.error);
      // Another tab has it open: it goes when that tab closes.
      req.onblocked = () => resolve(undefined);
    });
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

  /**
   * Writes all the records or none, and resolves once they are on disk.
   * @param {FileRecord[]} records
   */
  async putAll(records) {
    const transaction = (await this.#open()).transaction(STORE, 'readwrite');
    const done = new Promise((resolve, reject) => {
      transaction.oncomplete = () => resolve(undefined);
      transaction.onabort = () => reject(transaction.error);
    });
    for (const record of records) transaction.objectStore(STORE).put(record);
    await done;
  }

  /** @param {string} id */
  async delete(id) {
    await request((await this.#store('readwrite')).delete(id));
  }

  async clear() {
    await request((await this.#store('readwrite')).clear());
  }
}

/**
 * Brings back the files of the time when each account had a database of its
 * own, named after the user. Run it when that user signs in.
 * @param {string} userId The user's id in Auth Manager.
 * @param {FileStore} target
 */
export async function mergeUserFiles(userId, target) {
  const name = `${DB_NAME}:${userId}`;
  // Opening a database creates it, so look first where the browser can tell.
  if (indexedDB.databases && !(await indexedDB.databases()).some((db) => db.name === name)) return;
  await moveFiles(new FileStore(name), target);
}
