// Copied from launch-kit frontend dc53580; keep in sync by hand.
// The app is German-only: de is fixed and there is no language switch. en.json is kept for the
// locale parity guard test and a future switch. Only the e2e specs set a stored choice (English).
import { createI18n } from 'vue-i18n'
import de from './locales/de.json'
import en from './locales/en.json'

export const LOCALE_KEY = 'aff-locale'

function detectLocale() {
  try {
    const stored = localStorage.getItem(LOCALE_KEY)
    if (stored === 'en') return stored
  } catch {
    // Storage blocked (private mode): use the default.
  }
  return 'de'
}

export const i18n = createI18n({
  legacy: false,
  locale: detectLocale(),
  fallbackLocale: 'de',
  messages: { de, en },
})
