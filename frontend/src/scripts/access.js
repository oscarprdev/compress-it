/** @typedef {import('./auth.js').User} User */

/** The role the shared demo account has in Auth Manager. */
export const DEMO_ROLE = 'demo';

/** How many files a demo user can keep in the grid. */
export const DEMO_FILE_LIMIT = 5;

/** The permission that allows saving a file to the bucket (same name as the server's). */
export const STORE_PERMISSION = 'bucket:store';

/**
 * @typedef {Object} Access
 * @property {boolean} canStore Whether to offer saving files to the bucket.
 * @property {number} fileLimit How many files the grid holds, Infinity for no limit.
 */

/**
 * What a user may do, from their role in Auth Manager. This only decides what
 * the page shows: the server checks the permission again on every save.
 * @param {User | null} user Null when the server needs no sign-in.
 * @param {boolean} bucketReady Whether the server has a bucket to save to.
 * @returns {Access}
 */
export function accessFor(user, bucketReady) {
  const granted = user?.permissions.some((p) => p === '*' || p === STORE_PERMISSION) ?? false;
  return {
    canStore: bucketReady && granted,
    fileLimit: user?.role === DEMO_ROLE ? DEMO_FILE_LIMIT : Infinity,
  };
}
