// Money is {amount, currency}: signed minor units and a lowercase ISO 4217 code.
export function formatMoney({ amount, currency }, locale) {
  const format = new Intl.NumberFormat(locale, { style: 'currency', currency: currency.toUpperCase() })
  const digits = format.resolvedOptions().maximumFractionDigits
  return format.format(amount / 10 ** digits)
}

/**
 * Minor units of a typed amount in major units ("12,50" → 1250), or null when it is
 * not a non-negative number with at most the currency's decimals. `signed` also
 * accepts a leading "-" or "+" ("-12,50" → -1250).
 */
export function parseMajor(text, currency, { signed = false } = {}) {
  const match = (signed ? /^([+-]?)(\d+)(?:[.,](\d+))?$/ : /^()(\d+)(?:[.,](\d+))?$/).exec(text.trim())
  if (!match) return null
  const digits = new Intl.NumberFormat('en', { style: 'currency', currency: currency.toUpperCase() }).resolvedOptions().maximumFractionDigits
  const [, sign, whole, fraction = ''] = match
  if (fraction.length > digits) return null
  const minor = Number(whole + fraction.padEnd(digits, '0'))
  return sign === '-' ? -minor : minor
}

/** Basis points as a percentage in the locale (3000 → "30 %" in German). */
export function formatPercent(bp, locale) {
  return new Intl.NumberFormat(locale, { style: 'percent', maximumFractionDigits: 2 }).format(bp / 10000)
}
