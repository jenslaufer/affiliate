import { describe, it, expect } from 'vitest'
import { brandStyle, contrastRatio, textOnColor } from './brand.js'

describe('textOnColor', () => {
  it.each([
    ['#ffffff', '#000000'],
    ['#000000', '#ffffff'],
    ['#FFD400', '#000000'], // bright yellow
    ['#1d4ed8', '#ffffff'], // dark blue
    ['#0a7cff', '#000000'], // lighter blue: black has more contrast
    ['#c4302a', '#ffffff'], // red
    ['#777777', '#000000'],
  ])('%s gets %s', (bg, fg) => {
    expect(textOnColor(bg)).toBe(fg)
  })

  it('picks the text colour with the higher contrast ratio', () => {
    for (const bg of ['#123456', '#abcdef', '#ff00ff', '#00ff00', '#808080', '#3366cc']) {
      const other = textOnColor(bg) === '#000000' ? '#ffffff' : '#000000'
      expect(contrastRatio(bg, textOnColor(bg))).toBeGreaterThanOrEqual(contrastRatio(bg, other))
      // The better of black and white always reaches at least 4.58:1 (WCAG AA for normal text).
      expect(contrastRatio(bg, textOnColor(bg))).toBeGreaterThanOrEqual(4.5)
    }
  })
})

describe('contrastRatio', () => {
  it('is 21 for black on white and 1 for equal colours', () => {
    expect(contrastRatio('#000000', '#ffffff')).toBeCloseTo(21, 5)
    expect(contrastRatio('#5a5a5a', '#5a5a5a')).toBe(1)
  })
})

describe('brandStyle', () => {
  it('sets the brand colour and its readable text colour as custom properties', () => {
    expect(brandStyle('#FFD400')).toEqual({ '--brand': '#FFD400', '--on-brand': '#000000' })
  })

  it.each([undefined, null, '', 'red', '#fff', 'url(x)'])('falls back to the primary tokens for %s', (value) => {
    expect(brandStyle(value)).toEqual({ '--brand': 'var(--color-primary)', '--on-brand': 'var(--color-on-primary)' })
  })
})
