// Copied from launch-kit frontend dc53580; keep in sync by hand.
// Theme choice: 'system' (the default) follows prefers-color-scheme, 'light' and 'dark'
// pin it through data-theme on <html> (see style.css). No UI sets the choice. main.js applies it
// before mount; no inline script, the production CSP is script-src 'self'.
export const THEME_KEY = 'lk-theme'
const CHOICES = ['system', 'light', 'dark']

const valid = (choice) => (CHOICES.includes(choice) ? choice : 'system')

export function getThemeChoice() {
  try {
    return valid(localStorage.getItem(THEME_KEY))
  } catch {
    return 'system' // storage blocked (private mode)
  }
}

export function applyTheme(choice = getThemeChoice()) {
  const html = document.documentElement
  if (choice === 'system') html.removeAttribute('data-theme')
  else html.setAttribute('data-theme', choice)
}
