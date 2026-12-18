import { rmSync } from 'node:fs'
import { TMP } from './tmp.mjs'

export default () => rmSync(TMP, { recursive: true, force: true })
