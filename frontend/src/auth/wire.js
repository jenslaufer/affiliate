import { configureApi } from '../api/client.js'
import { peekReturnTo } from './oidc.js'
import { useAuthStore } from '../stores/auth.js'
import { getPendingTarget } from '../router/pending.js'

// Routes that must never be a return path: the callback would reuse a spent code.
const isTransient = (path) => /^\/(callback|error)(\/|\?|$)/.test(path)

/** Installs the auth hooks into the API client. Call once, after Pinia is installed. */
export function wireAuth(router, configure = configureApi) {
  const auth = useAuthStore()
  const returnPath = () => {
    const path = getPendingTarget() ?? router.currentRoute.value.fullPath
    return isTransient(path) ? peekReturnTo() : path
  }
  configure({
    getToken: () => auth.token,
    refresh: () => auth.refresh(),
    onUnauthorized: () => auth.login(returnPath()),
  })
}
