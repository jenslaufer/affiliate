import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import tailwindcss from '@tailwindcss/vite'

export default defineConfig({
  plugins: [vue(), tailwindcss()],
  // vue-i18n feature flags: Composition API only, so the legacy API stays out of the bundle.
  define: {
    __VUE_I18N_LEGACY_API__: false,
    __VUE_I18N_FULL_INSTALL__: true,
    __INTLIFY_PROD_DEVTOOLS__: false,
  },
  test: {
    environment: 'happy-dom',
    // Node 26 ships its own localStorage, which shadows happy-dom's.
    execArgv: ['--no-experimental-webstorage'],
    globals: true,
    include: ['src/**/*.test.js'],
    setupFiles: ['src/test/setup.js'],
  },
  // Local dev: the backend sends no CORS headers, so /v1 goes through the dev server, as Caddy does in production.
  server: { port: 3000, proxy: { '/v1': process.env.VITE_DEV_API ?? 'http://localhost:8080' } },
})
