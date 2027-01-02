import { isAdmin } from './access.js';
import { App } from './app.js';
import { AuthClient, SIGN_OUT_FAILED } from './auth.js';
import { CompressClient } from './compress-client.js';
import { ConfirmDialog } from './confirm-dialog.js';
import { Dropzone } from './dropzone.js';
import { FileStore, mergeUserFiles } from './file-store.js';
import { formatBytes } from './format.js';
import { GridView } from './grid-view.js';
import { bindSignIn, storageNotice } from './landing.js';
import { SignInDialog } from './sign-in-dialog.js';
import { Toaster } from './toast.js';
import { attachTooltip } from './tooltip.js';

/** Carries a message over the reload that follows a session ending. */
const NOTICE_KEY = 'compress-it.notice';
const SESSION_ENDED = 'Your session ended. Sign in again.';

/** @param {string} selector */
const find = (selector) => /** @type {HTMLElement} */ (document.querySelector(selector));

/** Where the admin signs in, whether there is a bucket and how big anonymous files may be. */
async function serverSettings() {
  try {
    const res = await fetch('/api/health');
    const body = res.ok ? await res.json() : {};
    return {
      config: body.auth ?? null,
      store: body.store === true,
      maxBytes: body.anonMaxBytes > 0 ? Number(body.anonMaxBytes) : Infinity,
    };
  } catch {
    return { config: null, store: false, maxBytes: Infinity };
  }
}

/**
 * Finds out whether the admin is signed in. Any other account is signed out,
 * after its files from before are back in this browser's database.
 * @param {AuthClient} auth
 * @param {FileStore} store
 * @returns {Promise<{ admin: import('./auth.js').User | null, problem?: string }>}
 */
async function resolveSession(auth, store) {
  if (!auth.token()) return { admin: null };
  let user;
  try {
    user = await auth.user();
  } catch {
    return { admin: null, problem: 'Couldn’t check your sign-in. You can still compress files.' };
  }
  if (!user) return { admin: null, problem: SESSION_ENDED };

  const moved = await mergeUserFiles(user.id, store).then(
    () => true,
    () => false,
  );
  const lost = moved ? '' : 'Your earlier files are safe but couldn’t be loaded. Sign in again to retry.';
  if (isAdmin(user)) return { admin: user, problem: lost };

  const ended = (await auth.signOut()) ? '' : SIGN_OUT_FAILED;
  return { admin: null, problem: `Only admins can sign in here. You’ve been signed out. ${ended} ${lost}`.trim() };
}

async function boot() {
  const settings = await serverSettings();
  const auth = settings.config ? new AuthClient(settings.config) : null;
  // One database whoever is signed in, so files never disappear.
  const store = new FileStore();
  const { admin, problem } = auth ? await resolveSession(auth, store) : { admin: null, problem: '' };

  if (auth && admin) {
    find('[data-user]').textContent = admin.email;
    find('[data-account]').hidden = false;
    find('[data-signout]').addEventListener('click', async () => {
      if (!(await auth.signOut())) sessionStorage.setItem(NOTICE_KEY, SIGN_OUT_FAILED);
      location.reload();
    });
  }

  const canStore = Boolean(admin) && settings.store;
  const maxBytes = admin ? Infinity : settings.maxBytes;
  find('[data-storage-notice]').textContent = storageNotice({ signedIn: Boolean(admin), canStore });
  if (Number.isFinite(maxBytes)) {
    const limit = find('[data-limit]');
    limit.textContent = `Max ${formatBytes(maxBytes)} per file.`;
    limit.hidden = false;
  }

  const toaster = new Toaster(find('[data-toaster]'));
  const dialog =
    auth && !admin
      ? new SignInDialog(
          /** @type {HTMLDialogElement} */ (find('[data-signin-dialog]')),
          auth,
          () => location.reload(),
          () => toaster.error(SIGN_OUT_FAILED),
        )
      : undefined;
  bindSignIn(find('[data-signin]'), {
    signedIn: Boolean(admin),
    open: dialog && (() => dialog.open()),
    notify: (message) => toaster.notice(message),
  });
  const app = new App({
    store,
    client: new CompressClient(
      '/api',
      // Only the admin sends a token.
      auth && admin
        ? {
            token: () => auth.token(),
            // Files stay in this browser, so nothing is lost by starting over signed out.
            expired: () => {
              auth.forget();
              sessionStorage.setItem(NOTICE_KEY, SESSION_ENDED);
              location.reload();
            },
          }
        : undefined,
    ),
    view: new GridView(document, { canStore }),
    maxBytes,
    notify: toaster,
    confirm: new ConfirmDialog(/** @type {HTMLDialogElement} */ (find('[data-confirm]'))),
  });
  new Dropzone(find('[data-dropzone]'), (files) => app.add(files));
  // Loaded before the page shows, so people with files never see the empty state flash by.
  await app.start().catch(() => toaster.error('Couldn’t load your files.'));
  attachTooltip(find('[data-tooltip]'));

  find('[data-boot]').hidden = true;
  find('[data-app]').hidden = false;

  const notice = sessionStorage.getItem(NOTICE_KEY) || problem;
  sessionStorage.removeItem(NOTICE_KEY);
  if (notice) toaster.error(notice);
}

boot();
