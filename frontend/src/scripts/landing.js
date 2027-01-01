/** What the page says and does for visitors before they have any files. */

const NOT_SET_UP = 'Sign-in isn’t set up on this server.';
const BROWSER_ONLY = 'Your files are saved in this browser only. Clear its data and they’re gone, so download the keepers.';

/**
 * Where the files are kept, told to whoever is looking.
 * @param {{ signedIn: boolean, canStore: boolean }} who
 */
export function storageNotice({ signedIn, canStore }) {
  if (canStore) return 'Your files are saved in this browser, unless you save one to the bucket.';
  return signedIn ? BROWSER_ONLY : `No sign-in? ${BROWSER_ONLY}`;
}

/**
 * The sign-in button in the top bar: there for everyone who isn't signed in,
 * even on a server without sign-in, where it says so.
 * @param {HTMLElement} button
 * @param {{ signedIn: boolean, open?: () => void, notify: (message: string) => void }} options
 *   open shows the sign-in dialog; leave it out when the server has no sign-in.
 */
export function bindSignIn(button, { signedIn, open, notify }) {
  button.hidden = signedIn;
  if (signedIn) return;
  button.addEventListener('click', () => (open ? open() : notify(NOT_SET_UP)));
}
