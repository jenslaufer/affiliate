import { describe, it, expect } from 'vitest'
import { formatMoney, formatPercent, parseMajor } from './money.js'

// Intl separates number and symbol with a no-break space.
const nbsp = (s) => s.replace(/ /g, ' ')

describe('formatMoney', () => {
  it('formats minor units in German', () => {
    expect(formatMoney({ amount: 1659, currency: 'eur' }, 'de')).toBe(nbsp('16,59 €'))
  })
  it('keeps the sign', () => {
    expect(formatMoney({ amount: -2000, currency: 'eur' }, 'de')).toBe(nbsp('-20,00 €'))
  })
  it('formats in English', () => {
    expect(formatMoney({ amount: 1659, currency: 'eur' }, 'en')).toBe('€16.59')
  })
  it('uses the currency exponent', () => {
    expect(formatMoney({ amount: 500, currency: 'jpy' }, 'en')).toBe('¥500')
  })
})

describe('parseMajor', () => {
  it('turns a decimal in major units into minor units', () => {
    expect(parseMajor('12.50', 'eur')).toBe(1250)
    expect(parseMajor('12,5', 'eur')).toBe(1250)
    expect(parseMajor('500', 'jpy')).toBe(500)
    expect(parseMajor('0.07', 'eur')).toBe(7)
  })
  it('rejects what is not a non-negative amount', () => {
    for (const bad of ['', 'abc', '-1', '1.234', '1,2,3']) expect(parseMajor(bad, 'eur')).toBeNull()
    expect(parseMajor('1.5', 'jpy')).toBeNull()
  })
})

describe('parseMajor signed', () => {
  it('accepts a sign only when asked', () => {
    expect(parseMajor('-5.50', 'eur', { signed: true })).toBe(-550)
    expect(parseMajor('+5,5', 'eur', { signed: true })).toBe(550)
    expect(parseMajor('7', 'eur', { signed: true })).toBe(700)
    expect(parseMajor('-5.50', 'eur')).toBeNull()
  })
  it('still rejects malformed signed input', () => {
    for (const bad of ['-', '--1', '- 1', '-1.234', '+-1']) expect(parseMajor(bad, 'eur', { signed: true })).toBeNull()
  })
})

describe('formatPercent', () => {
  it('formats basis points per locale', () => {
    expect(formatPercent(3000, 'de')).toBe(nbsp('30 %'))
    expect(formatPercent(1250, 'en')).toBe('12.5%')
  })
})
