// Preview of the e2e build. /v1 goes to the backend, as Caddy does in production
// (the backend sends no CORS headers).
import { readFileSync } from 'node:fs'
import { defineConfig, mergeConfig } from 'vite'
import base from '../vite.config.js'
import { API, APP, OIDC } from './ports.mjs'

// Serve the production CSP (read from the nginx template, with the mock issuer's origin), so
// the e2e run fails on anything the policy blocks.
const csp = readFileSync(new URL('../nginx/default.conf.template', import.meta.url), 'utf8')
  .match(/add_header Content-Security-Policy "([^"]+)"/)[1]
  .replace('${OIDC_ISSUER_ORIGIN}', OIDC)

export default mergeConfig(
  base,
  defineConfig({
    build: { outDir: 'dist-e2e' },
    preview: { headers: { 'Content-Security-Policy': csp }, host: '127.0.0.1', port: Number(new URL(APP).port), strictPort: true, proxy: { '/v1': API } },
  }),
)
