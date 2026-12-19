// @ts-check
import { defineConfig } from 'astro/config';

// In dev, API calls go to the local Go server.
export default defineConfig({
  vite: {
    server: {
      proxy: {
        '/api': 'http://127.0.0.1:8080',
      },
    },
  },
});
