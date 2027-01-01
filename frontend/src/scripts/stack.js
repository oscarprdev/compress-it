/**
 * The versions of one file, each in its own format, form a stack.
 * @typedef {Pick<import('./file-store.js').FileRecord, 'id' | 'stack' | 'raisedAt'>} Version
 */

/**
 * The stack a version belongs to. A file that was never converted is a stack of one.
 * @param {Version} version
 */
export function stackOf({ id, stack }) {
  return stack ?? id;
}

/**
 * Sorts the versions of a stack from back to front.
 * @template {Version} T
 * @param {T[]} versions
 * @returns {T[]}
 */
export function backToFront(versions) {
  return [...versions].sort((a, b) => (a.raisedAt ?? 0) - (b.raisedAt ?? 0));
}

/**
 * The version on top of each stack, so a file counts once however many formats it has.
 * @template {Version} T
 * @param {T[]} versions
 * @returns {T[]}
 */
export function topVersions(versions) {
  // Later entries replace earlier ones, so the front one stays.
  return [...new Map(backToFront(versions).map((v) => [stackOf(v), v])).values()];
}
