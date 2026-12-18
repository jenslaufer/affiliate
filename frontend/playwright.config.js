import { defineConfig } from '@playwright/test'
import { API, APP, CLIENT_ID, ISSUER } from './e2e/ports.mjs'

const env = { VITE_OIDC_ISSUER_URL: ISSUER, VITE_OIDC_CLIENT_ID: CLIENT_ID, VITE_API_BASE: '' }

export default defineConfig({
  testDir: 'e2e',
  testMatch: '*.spec.js',
  globalTeardown: './e2e/global-teardown.mjs',
  // The specs share one backend and database; they run in order, one at a time.
  workers: 1,
  fullyParallel: false,
  reporter: 'list',
  use: { baseURL: APP, locale: 'en-US', trace: 'retain-on-failure' },
  webServer: [
    { command: 'node e2e/mock-oidc.mjs', url: `${ISSUER}/jwks`, reuseExistingServer: false },
    { command: 'node e2e/start-backend.mjs', url: `${API}/healthz`, reuseExistingServer: false, timeout: 120_000 },
    {
      command: 'npx vite build -c e2e/vite.config.js && npx vite preview -c e2e/vite.config.js',
      url: APP,
      reuseExistingServer: false,
      timeout: 120_000,
      env,
    },
  ],
})
