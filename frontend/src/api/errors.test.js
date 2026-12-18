import { describe, it, expect } from 'vitest'
import { problemCode, errorMessage } from './errors.js'
import de from '../locales/de.json'
import en from '../locales/en.json'

describe('problemCode', () => {
  it('reads code from a problem body', () => expect(problemCode({ code: 'slug_taken' })).toBe('slug_taken'))
  it.each([undefined, null, {}, 'x', { code: 3 }])('falls back to unknown for %j', (e) => {
    expect(problemCode(e)).toBe('unknown')
  })
})

describe('errorMessage', () => {
  const t = (key) => `T:${key}`
  const te = (key) => key in { 'errors.slug_taken': 1, 'errors.unknown': 1 }

  it('translates a known code', () => {
    expect(errorMessage({ code: 'slug_taken' }, t, te)).toBe('T:errors.slug_taken')
  })
  it('falls back to errors.unknown for an unknown code', () => {
    expect(errorMessage({ code: 'brand_new' }, t, te)).toBe('T:errors.unknown')
  })
})

describe('error locales', () => {
  it('hold the same codes in de and en, with a fallback', () => {
    expect(Object.keys(de.errors).sort()).toEqual(Object.keys(en.errors).sort())
    expect(en.errors.unknown).toBeTruthy()
  })
})
