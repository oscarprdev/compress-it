/** @typedef {import('./file-store.js').FileRecord} FileRecord */
/** @typedef {import('./file-store.js').FileStore} FileStore */
/** @typedef {import('./compress-client.js').CompressClient} CompressClient */
/** @typedef {import('./grid-view.js').GridView} GridView */
/** @typedef {import('./toast.js').Notifier} Notifier */
/** @typedef {import('./confirm-dialog.js').Confirmer} Confirmer */

import { alwaysYes } from './confirm-dialog.js';
import { plural } from './format.js';
import { silent } from './toast.js';

/**
 * Makes a server message read as a sentence.
 * @param {string} message
 */
function sentence(message) {
  const text = message.charAt(0).toUpperCase() + message.slice(1);
  return text.endsWith('.') ? text : `${text}.`;
}

/** Runs at most `limit` tasks at the same time. */
class TaskQueue {
  #limit;
  #running = 0;
  /** @type {Array<() => Promise<void>>} */
  #tasks = [];

  /** @param {number} limit */
  constructor(limit) {
    this.#limit = limit;
  }

  /** @param {() => Promise<void>} task */
  push(task) {
    this.#tasks.push(task);
    this.#next();
  }

  #next() {
    while (this.#running < this.#limit && this.#tasks.length) {
      const task = /** @type {() => Promise<void>} */ (this.#tasks.shift());
      this.#running++;
      task().finally(() => {
        this.#running--;
        this.#next();
      });
    }
  }
}

/** Wires storage, server and view together. */
export class App {
  #store;
  #client;
  #view;
  #queue;
  /** Latest request per file, so a slow old response never wins. */
  #latest = new Map();
  #limit;
  #onUsage;
  #onRejected;
  #notify;
  #confirm;
  /** Adds run one after another, so two quick drops can't go over the limit. */
  #adding = Promise.resolve();

  /**
   * @param {Object} deps
   * @param {FileStore} deps.store
   * @param {CompressClient} deps.client
   * @param {GridView} deps.view
   * @param {number} [deps.concurrency]
   * @param {number} [deps.limit] Most files the grid can hold. Infinity for no limit.
   * @param {(count: number, limit: number) => void} [deps.onUsage] Called whenever the number of files changes.
   * @param {(skipped: number, limit: number) => void} [deps.onRejected] Called when files didn't fit.
   * @param {Notifier} [deps.notify] Tells the user how a save or a removal went.
   * @param {Confirmer} [deps.confirm] Asks before every file is removed at once.
   */
  constructor({
    store,
    client,
    view,
    concurrency = 2,
    limit = Infinity,
    onUsage = () => {},
    onRejected = () => {},
    notify = silent,
    confirm = alwaysYes,
  }) {
    this.#store = store;
    this.#client = client;
    this.#view = view;
    this.#queue = new TaskQueue(concurrency);
    this.#limit = limit;
    this.#onUsage = onUsage;
    this.#onRejected = onRejected;
    this.#notify = notify;
    this.#confirm = confirm;

    view.bind({
      onFormat: (id, format) => this.#enqueue(id, format),
      onRetry: (id) => this.#enqueue(id),
      onStore: (id) => this.save(id),
      onDownload: (id) => this.download(id),
      onRemove: (id) => this.remove(id),
      onClear: () => this.clear(),
    });
  }

  async start() {
    const records = await this.#store.all();
    for (const record of records) {
      // A save that was still running when the page closed never finished.
      if (record.bucket?.state === 'saving') {
        record.bucket = undefined;
        await this.#store.put(record);
      }
      this.#view.render(record);
      // Finish files that were still compressing when the page closed.
      if (record.status === 'working') this.#enqueue(record.id);
    }
    this.#view.summarize(records, this.#limit);
    this.#onUsage(records.length, this.#limit);
  }

  /**
   * Adds as many files as fit under the limit and reports the rest.
   * @param {File[]} files
   */
  add(files) {
    this.#adding = this.#adding.catch(() => {}).then(() => this.#addAll(files));
    return this.#adding;
  }

  /** @param {File[]} files */
  async #addAll(files) {
    const room = Math.max(0, this.#limit - (await this.#store.all()).length);
    const accepted = files.slice(0, room);
    for (const file of accepted) {
      /** @type {FileRecord} */
      const record = {
        id: crypto.randomUUID(),
        name: file.name,
        type: file.type,
        size: file.size,
        createdAt: Date.now(),
        original: file,
        status: 'working',
      };
      await this.#store.put(record);
      this.#view.render(record);
      this.#enqueue(record.id);
    }
    await this.#countChanged();
    // After the count, so the message isn't wiped by it.
    if (accepted.length < files.length) this.#onRejected(files.length - accepted.length, this.#limit);
  }

  /** @param {string} id */
  async download(id) {
    const record = await this.#store.get(id);
    if (!record?.output) return;
    const url = URL.createObjectURL(record.output);
    const a = document.createElement('a');
    a.href = url;
    a.download = record.outputName ?? record.name;
    document.body.append(a);
    a.click();
    a.remove();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  }

  /**
   * Saves the current compressed file in the bucket. The server refuses users
   * without the permission, so a hidden button isn't the only guard.
   * @param {string} id
   */
  async save(id) {
    const record = await this.#store.get(id);
    if (!record?.output || record.bucket?.state === 'saving') return;
    const format = record.format ?? '';
    const { output, outputName = record.name } = record;

    await this.#setBucket(id, { state: 'saving', format });
    try {
      const key = await this.#client.store(output, outputName);
      await this.#setBucket(id, { state: 'saved', format, key });
      this.#notify.success('Saved to the bucket');
    } catch (err) {
      await this.#setBucket(id, undefined);
      const reason = err instanceof Error ? err.message : String(err);
      this.#notify.error(`Couldn’t save to the bucket. ${sentence(reason)}`);
    }
  }

  /**
   * Updates only the bucket state, on the latest copy of the record: the file
   * may have been converted or removed while it was uploading.
   * @param {string} id
   * @param {FileRecord['bucket']} bucket
   */
  async #setBucket(id, bucket) {
    const record = await this.#store.get(id);
    if (!record) return;
    record.bucket = bucket;
    await this.#store.put(record);
    this.#view.render(record);
  }

  /**
   * Removes one file right away and offers Undo, instead of asking first.
   * @param {string} id
   */
  async remove(id) {
    const record = await this.#store.get(id);
    if (!record) return;
    this.#latest.delete(id);
    await this.#store.delete(id);
    this.#view.remove(id);
    await this.#countChanged();
    this.#notify.notice(`Removed “${record.name}”`, {
      action: { label: 'Undo', onClick: () => this.#restore(record) },
    });
  }

  /**
   * Puts a removed file back, if it still fits under the limit.
   * @param {FileRecord} record
   */
  #restore(record) {
    this.#adding = this.#adding
      .catch(() => {})
      .then(async () => {
        if (await this.#store.get(record.id)) return;
        if ((await this.#store.all()).length >= this.#limit) return this.#onRejected(1, this.#limit);
        // An upload that was running when it was removed never finished.
        if (record.bucket?.state === 'saving') record.bucket = undefined;
        await this.#store.put(record);
        this.#view.render(record);
        if (record.status === 'working') this.#enqueue(record.id);
        await this.#countChanged();
      });
    return this.#adding;
  }

  async clear() {
    const count = (await this.#store.all()).length;
    if (!count) return;
    const confirmed = await this.#confirm.ask({
      title: 'Remove all files?',
      description: plural(count, {
        one: 'The file will be removed from this browser. You can’t undo this.',
        other: 'All {n} files will be removed from this browser. You can’t undo this.',
      }),
      action: plural(count, { one: 'Remove file', other: 'Remove all files' }),
    });
    if (!confirmed) return;
    this.#latest.clear();
    await this.#store.clear();
    this.#view.clear();
    this.#onUsage(0, this.#limit);
  }

  /**
   * Shows the file as working right away and compresses it when there's room.
   * @param {string} id
   * @param {string} [format]
   */
  async #enqueue(id, format) {
    const record = await this.#store.get(id);
    if (!record) return;
    const token = Symbol(id);
    this.#latest.set(id, token);

    record.status = 'working';
    record.error = undefined;
    if (format) record.format = format;
    await this.#store.put(record);
    this.#view.render(record);

    this.#queue.push(() => this.#compress(id, token));
  }

  /**
   * @param {string} id
   * @param {symbol} token
   */
  async #compress(id, token) {
    const isCurrent = () => this.#latest.get(id) === token;
    if (!isCurrent()) return;

    const source = await this.#store.get(id);
    if (!source) return;

    /** @type {Partial<FileRecord>} */
    let changes;
    try {
      const result = await this.#client.compress(source.original, source.name, source.format);
      if (!isCurrent()) return;
      changes = {
        status: 'ready',
        format: result.format,
        formats: result.formats,
        output: result.blob,
        outputName: result.filename,
      };
    } catch (err) {
      if (!isCurrent()) return;
      changes = { status: 'error', error: err instanceof Error ? err.message : String(err) };
    }

    // Read it again: a save may have updated the bucket state while this compressed.
    const record = await this.#store.get(id);
    if (!record) return;
    Object.assign(record, changes);
    await this.#store.put(record);
    this.#view.render(record);
    await this.#summarize();
  }

  /** Refreshes the totals and returns how many files there are. */
  async #summarize() {
    const records = await this.#store.all();
    this.#view.summarize(records, this.#limit);
    return records.length;
  }

  /** Like #summarize, for when files were added or removed. */
  async #countChanged() {
    this.#onUsage(await this.#summarize(), this.#limit);
  }
}
