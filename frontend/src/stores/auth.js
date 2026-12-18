import { defineStore } from 'pinia'
import { computed, ref } from 'vue'
import * as oidc from '../auth/oidc.js'

export const useAuthStore = defineStore('auth', () => {
  // Memory is the source of truth; sessionStorage only survives a reload.
  const tokens = ref(oidc.loadTokens())
  const token = computed(() => tokens.value?.access_token ?? null)
  const isLoggedIn = computed(() => !!token.value)

  function setTokens(next) {
    tokens.value = next
    oidc.storeTokens(next)
  }

  const login = (returnTo) => oidc.login(returnTo)

  async function completeLogin(url) {
    setTokens(await oidc.handleCallback(url))
    return oidc.takeReturnTo()
  }

  let inflight = null
  /** Resolves true when new tokens are in place. Concurrent calls share one request. */
  function refresh() {
    const refreshToken = tokens.value?.refresh_token
    if (!refreshToken) return Promise.resolve(false)
    inflight ??= oidc
      .refresh(refreshToken)
      // A server that does not rotate refresh tokens omits it: keep the old one.
      .then((next) => (setTokens({ ...next, refresh_token: next.refresh_token ?? refreshToken, id_token: next.id_token ?? tokens.value?.id_token }), true))
      .catch((error) => {
        // A rejection ends the session. A network error keeps the tokens but still returns false,
        // so the caller treats the request as unauthorized.
        if (error.rejected) logout()
        return false
      })
      .finally(() => { inflight = null })
    return inflight
  }

  function logout() {
    setTokens(null)
  }

  /** The user's sign-out: forget the tokens, then end the Launch Kit session too. */
  function signOut() {
    const idToken = tokens.value?.id_token
    logout()
    oidc.endSession(idToken)
  }

  return { token, isLoggedIn, login, completeLogin, refresh, logout, signOut }
})
