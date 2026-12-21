import { accessFor, DEMO_ROLE } from './access.js';
import { App } from './app.js';
import { AuthClient } from './auth.js';
import { CompressClient } from './compress-client.js';
import { ConfirmDialog } from './confirm-dialog.js';
import { DemoToast } from './demo-toast.js';
import { Dropzone } from './dropzone.js';
import { FileStore } from './file-store.js';
import { plural } from './format.js';
import { GridView } from './grid-view.js';
import { LoginView } from './login-view.js';
import { Toaster } from './toast.js';

/** @param {string} selector */
const find = (selector) => /** @type {HTMLElement} */ (document.querySelector(selector));

/** Swaps the loading skeleton for the screen that is ready. */
function ready() {
  find('[data-boot]').hidden = true;
}

/** Finds out whether the server wants a sign-in, where it happens and whether there is a demo account. */
async function serverSettings() {
  try {
    const res = await fetch('/api/health');
    const body = res.ok ? await res.json() : {};
    return { config: body.auth ?? null, demo: body.demo === true, store: body.store === true };
  } catch {
    return { config: null, demo: false, store: false };
  }
}

/**
 * @param {AuthClient | null} auth
 * @param {import('./auth.js').User | null} user
 * @param {boolean} bucketReady
 */
async function startApp(auth, user, bucketReady) {
  const access = accessFor(user, bucketReady);
  // One database per user, so accounts sharing this browser keep their files apart.
  const store = user ? FileStore.forUser(user.id) : new FileStore();
  // Files from before that belong to whoever owns this browser, never to the demo account.
  if (user && user.role !== DEMO_ROLE) await store.adoptLegacy().catch(() => {});
  const dropzone = new Dropzone(find('[data-dropzone]'), (files) => app.add(files));
  const toaster = new Toaster(find('[data-toaster]'));
  const app = new App({
    store,
    client: new CompressClient(
      '/api',
      auth && {
        token: () => auth.token(),
        // Files stay in this browser, so nothing is lost by starting over at the sign-in.
        expired: () => {
          auth.forget();
          location.reload();
        },
      },
    ),
    view: new GridView(document, { canStore: access.canStore }),
    limit: access.fileLimit,
    onUsage: (count, limit) => dropzone.setUsage(count, limit),
    onRejected: (skipped, limit) =>
      toaster.notice(
        `${plural(skipped, { one: '{n} file wasn’t added.', other: '{n} files weren’t added.' })} Demo accounts keep up to ${plural(limit, { one: '{n} file', other: '{n} files' })}. Remove one to add another.`,
      ),
    notify: toaster,
    confirm: new ConfirmDialog(/** @type {HTMLDialogElement} */ (find('[data-confirm]'))),
  });
  app.start();
  document.title = 'Files · compress-it';
  ready();
  find('[data-app]').hidden = false;
}

async function boot() {
  const { config, demo, store } = await serverSettings();
  if (!config) return startApp(null, null, store);

  const auth = new AuthClient(config);
  const user = await auth.user().catch(() => null);
  if (!user) {
    const login = new LoginView(find('[data-login]'), auth, () => location.reload());
    document.title = 'Sign in · compress-it';
    ready();
    login.show();
    if (demo) new DemoToast(find('[data-demo]'), auth, () => location.reload()).show();
    return;
  }

  find('[data-user]').textContent = user.email;
  find('[data-account]').hidden = false;
  find('[data-signout]').addEventListener('click', async () => {
    await auth.signOut();
    location.reload();
  });
  startApp(auth, user, store);
}

boot();
