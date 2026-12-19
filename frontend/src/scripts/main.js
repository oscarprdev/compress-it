import { App } from './app.js';
import { CompressClient } from './compress-client.js';
import { Dropzone } from './dropzone.js';
import { FileStore } from './file-store.js';
import { GridView } from './grid-view.js';

const app = new App({
  store: new FileStore(),
  client: new CompressClient('/api'),
  view: new GridView(document),
});

const zone = /** @type {HTMLElement} */ (document.querySelector('[data-dropzone]'));
new Dropzone(zone, (files) => app.add(files));

app.start();
