// @ts-check
import { defineConfig } from 'astro/config';

// In dev, API calls go to the local Go server.
export default defineConfig({
  // The server's Content-Security-Policy allows no inline scripts, styles or
  // data: fonts, so everything stays in its own file.
  build: { inlineStylesheets: 'never' },
  vite: {
    build: { assetsInlineLimit: 0 },
    server: {
      proxy: {
        '/api': 'http://127.0.0.1:8080',
      },
    },
  },
});
