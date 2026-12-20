import { App } from './app.js';
import { AuthClient } from './auth.js';
import { CompressClient } from './compress-client.js';
import { DemoToast } from './demo-toast.js';
import { Dropzone } from './dropzone.js';
import { FileStore } from './file-store.js';
import { GridView } from './grid-view.js';
import { LoginView } from './login-view.js';

/** @param {string} selector */
const find = (selector) => /** @type {HTMLElement} */ (document.querySelector(selector));

/** Finds out whether the server wants a sign-in, where it happens and whether there is a demo account. */
async function serverSettings() {
  try {
    const res = await fetch('/api/health');
    const body = res.ok ? await res.json() : {};
    return { config: body.auth ?? null, demo: body.demo === true };
  } catch {
    return { config: null, demo: false };
  }
}

/** @param {AuthClient | null} auth */
function startApp(auth) {
  const app = new App({
    store: new FileStore(),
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
    view: new GridView(document),
  });
  new Dropzone(find('[data-dropzone]'), (files) => app.add(files));
  app.start();
  find('[data-app]').hidden = false;
}

async function boot() {
  const { config, demo } = await serverSettings();
  if (!config) return startApp(null);

  const auth = new AuthClient(config);
  const user = await auth.user().catch(() => null);
  if (!user) {
    const login = new LoginView(find('[data-login]'), auth, () => location.reload());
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
  startApp(auth);
}

boot();
