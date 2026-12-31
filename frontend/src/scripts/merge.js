/**
 * The parts of a FileStore that moving files needs.
 * @typedef {Object} Movable
 * @property {() => Promise<Array<{ id: string }>>} all
 * @property {(records: any[]) => Promise<void>} putAll Resolves once all are written, or rejects.
 * @property {() => Promise<void>} destroy
 */

/**
 * Moves every file of source into target. A file the target already has stays
 * as it is there. The source is destroyed only after the copy succeeded, so a
 * failure loses nothing and can be tried again.
 * @param {Movable} source
 * @param {Movable} target
 * @returns {Promise<number>} How many files the source had.
 */
export async function moveFiles(source, target) {
  const records = await source.all();
  if (records.length) {
    const present = new Set((await target.all()).map((r) => r.id));
    await target.putAll(records.filter((r) => !present.has(r.id)));
  }
  await source.destroy();
  return records.length;
}
