import { resolve } from 'node:path'

/** Scratch dir of the e2e backend (binary and database). Git-ignored. */
export const TMP = resolve(import.meta.dirname, '.tmp')
