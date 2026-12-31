/** The role in Auth Manager that may sign in here. The server checks it too. */
const ADMIN_ROLE = 'admin';

/**
 * Whether this account is the admin of the app. It only decides what the page
 * shows: the server checks the role again on every request.
 * @param {import('./auth.js').User | null} user
 */
export function isAdmin(user) {
  return user?.role === ADMIN_ROLE;
}
