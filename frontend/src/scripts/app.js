/** @typedef {import('./file-store.js').FileRecord} FileRecord */
/** @typedef {import('./file-store.js').FileStore} FileStore */
/** @typedef {import('./compress-client.js').CompressClient} CompressClient */
/** @typedef {import('./grid-view.js').GridView} GridView */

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
   */
  constructor({ store, client, view, concurrency = 2, limit = Infinity, onUsage = () => {}, onRejected = () => {} }) {
    this.#store = store;
    this.#client = client;
    this.#view = view;
    this.#queue = new TaskQueue(concurrency);
    this.#limit = limit;
    this.#onUsage = onUsage;
    this.#onRejected = onRejected;

    view.bind({
      onFormat: (id, format) => this.#enqueue(id, format),
      onRetry: (id) => this.#enqueue(id),
      onDownload: (id) => this.download(id),
      onRemove: (id) => this.remove(id),
      onClear: () => this.clear(),
    });
  }

  async start() {
    const records = await this.#store.all();
    for (const record of records) {
      this.#view.render(record);
      // Finish files that were still compressing when the page closed.
      if (record.status === 'working') this.#enqueue(record.id);
    }
    this.#view.summarize(records);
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
      this.#view.render(record, { prepend: true });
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

  /** @param {string} id */
  async remove(id) {
    this.#latest.delete(id);
    await this.#store.delete(id);
    this.#view.remove(id);
    await this.#countChanged();
  }

  async clear() {
    if (!confirm('Remove all files?')) return;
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

    const record = await this.#store.get(id);
    if (!record) return;

    try {
      const result = await this.#client.compress(record.original, record.name, record.format);
      if (!isCurrent()) return;
      Object.assign(record, {
        status: 'ready',
        format: result.format,
        formats: result.formats,
        output: result.blob,
        outputName: result.filename,
      });
    } catch (err) {
      if (!isCurrent()) return;
      record.status = 'error';
      record.error = err instanceof Error ? err.message : String(err);
    }

    await this.#store.put(record);
    this.#view.render(record);
    await this.#summarize();
  }

  /** Refreshes the totals and returns how many files there are. */
  async #summarize() {
    const records = await this.#store.all();
    this.#view.summarize(records);
    return records.length;
  }

  /** Like #summarize, for when files were added or removed. */
  async #countChanged() {
    this.#onUsage(await this.#summarize(), this.#limit);
  }
}
