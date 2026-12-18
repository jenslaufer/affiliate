// Copied from launch-kit frontend dc53580; keep in sync by hand.
import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest'
import { THEME_KEY, getThemeChoice, applyTheme } from '../theme.js'

const html = document.documentElement
const throwingStorage = {
  getItem: () => { throw new Error('SecurityError') },
  setItem: () => { throw new Error('SecurityError') },
}

beforeEach(() => {
  localStorage.clear()
  html.removeAttribute('data-theme')
})

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('getThemeChoice', () => {
  it('uses the storage key lk-theme', () => {
    expect(THEME_KEY).toBe('lk-theme')
  })

  it('returns system when nothing is stored', () => {
    expect(getThemeChoice()).toBe('system')
  })

  it.each(['light', 'dark', 'system'])('returns a stored %s', (choice) => {
    localStorage.setItem(THEME_KEY, choice)
    expect(getThemeChoice()).toBe(choice)
  })

  it('returns system for an invalid stored value', () => {
    localStorage.setItem(THEME_KEY, 'blue')
    expect(getThemeChoice()).toBe('system')
  })

  it('returns system when localStorage throws', () => {
    vi.stubGlobal('localStorage', throwingStorage)
    expect(getThemeChoice()).toBe('system')
  })
})

describe('applyTheme', () => {
  it('applies the stored choice', () => {
    localStorage.setItem(THEME_KEY, 'dark')
    applyTheme()
    expect(html.getAttribute('data-theme')).toBe('dark')
  })

  it('leaves data-theme unset when nothing is stored', () => {
    applyTheme()
    expect(html.hasAttribute('data-theme')).toBe(false)
  })

  it('removes a stale data-theme for an invalid stored value', () => {
    html.setAttribute('data-theme', 'dark')
    localStorage.setItem(THEME_KEY, 'blue')
    applyTheme()
    expect(html.hasAttribute('data-theme')).toBe(false)
  })

  it('falls back to the system theme when localStorage throws', () => {
    html.setAttribute('data-theme', 'dark')
    vi.stubGlobal('localStorage', throwingStorage)
    expect(() => applyTheme()).not.toThrow()
    expect(html.hasAttribute('data-theme')).toBe(false)
  })
})
