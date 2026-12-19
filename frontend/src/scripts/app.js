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

  /**
   * @param {{ store: FileStore, client: CompressClient, view: GridView, concurrency?: number }} deps
   */
  constructor({ store, client, view, concurrency = 2 }) {
    this.#store = store;
    this.#client = client;
    this.#view = view;
    this.#queue = new TaskQueue(concurrency);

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
  }

  /** @param {File[]} files */
  async add(files) {
    for (const file of files) {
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
    await this.#summarize();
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
    await this.#summarize();
  }

  async clear() {
    if (!confirm('Remove all files?')) return;
    this.#latest.clear();
    await this.#store.clear();
    this.#view.clear();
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

  async #summarize() {
    this.#view.summarize(await this.#store.all());
  }
}
