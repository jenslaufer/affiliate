// Builds the backend, seeds a fresh temp database and serves it. Runs until Playwright stops it.
import { spawn, spawnSync } from 'node:child_process'
import { mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { join, resolve } from 'node:path'
import { TMP } from './tmp.mjs'
import { API, APP, AUDIENCE, CLIENT_ID, ISSUER } from './ports.mjs'

const backend = resolve(import.meta.dirname, '../../backend')
// A fixed, git-ignored dir: a crashed earlier run is wiped here, and globalTeardown removes it too.
const dir = TMP
rmSync(dir, { recursive: true, force: true })
mkdirSync(dir, { recursive: true })
process.on('exit', () => rmSync(dir, { recursive: true, force: true }))
const bin = join(dir, 'affiliate')
const env = {
  ...process.env,
  DATABASE_PATH: join(dir, 'e2e.db'),
  LISTEN_ADDR: new URL(API).host,
  PUBLIC_BASE_URL: APP,
  OIDC_ISSUER: ISSUER,
  OIDC_JWKS_URI: `${ISSUER}/jwks`,
  OIDC_AUDIENCE: AUDIENCE,
  TERMS_VERSION: 'e2e-1',
  STRIPE_ACCOUNTS: 'test',
  STRIPE_TEST_API_KEY: 'sk_test_fake',
  STRIPE_TEST_WEBHOOK_SECRET: 'whsec_fake',
}

const run = (cmd, args, cwd) => {
  const { status } = spawnSync(cmd, args, { cwd, env, stdio: 'inherit' })
  if (status !== 0) process.exit(status ?? 1)
}
run('go', ['build', '-o', bin, './cmd/affiliate'], backend)

// The SPA resolves its program from the request host; configure the migrated 'solytics'
// program for 127.0.0.1 and the mock issuer. Built from ports.mjs so there is no drift.
const seed = JSON.parse(readFileSync(resolve(import.meta.dirname, 'seed.json'), 'utf8'))
seed.programs = [
  {
    slug: 'solytics', name: 'Demo', hosts: [new URL(API).hostname],
    oidc_issuer: ISSUER, oidc_jwks_uri: `${ISSUER}/jwks`, oidc_client_id: CLIENT_ID,
    oidc_audience: AUDIENCE, terms_version: 'e2e-1', font: 'system',
  },
]
const seedPath = join(dir, 'seed.json')
writeFileSync(seedPath, JSON.stringify(seed))
run(bin, ['seed', '--file', seedPath], backend)

const server = spawn(bin, ['serve'], { env, stdio: 'inherit' })
const stop = () => {
  server.kill('SIGTERM')
}
process.on('SIGTERM', stop)
process.on('SIGINT', stop)
server.on('exit', (code) => process.exit(code ?? 0))
