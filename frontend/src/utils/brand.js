// Brand colour of a product partner page (/p/:slug). The only place a colour that is not a
// role token may reach the UI; ProductPartnerView sets the result with :style (CSSOM, so the
// CSP style-src 'self' allows it). designGuard.test.js keeps --brand out of every other file.
const HEX = /^#[0-9a-f]{6}$/i
const BLACK = '#000000'
const WHITE = '#ffffff'

/** WCAG 2 relative luminance of a #RRGGBB colour. */
function luminance(hex) {
  const [r, g, b] = [1, 3, 5].map((i) => {
    const c = parseInt(hex.slice(i, i + 2), 16) / 255
    return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4
  })
  return 0.2126 * r + 0.7152 * g + 0.0722 * b
}

/** WCAG 2 contrast ratio of two #RRGGBB colours, 1 to 21. */
export function contrastRatio(a, b) {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x)
  return (hi + 0.05) / (lo + 0.05)
}

/** Black or white, whichever reads better on `hex`. The better one always reaches 4.58:1. */
export const textOnColor = (hex) => (contrastRatio(hex, BLACK) >= contrastRatio(hex, WHITE) ? BLACK : WHITE)

/** Custom properties for :style. Without a valid brand colour the page uses the primary tokens. */
export function brandStyle(hex) {
  if (!HEX.test(hex ?? '')) return { '--brand': 'var(--color-primary)', '--on-brand': 'var(--color-on-primary)' }
  return { '--brand': hex, '--on-brand': textOnColor(hex) }
}
