import { describe, it, expect, vi, afterEach } from 'vitest'
import { downloadBlob } from './download.js'

afterEach(() => {
  vi.useRealTimers()
  vi.restoreAllMocks()
})

describe('downloadBlob', () => {
  it('clicks a temporary link with the file name and revokes the URL', () => {
    vi.useFakeTimers()
    URL.createObjectURL = vi.fn(() => 'blob:x')
    URL.revokeObjectURL = vi.fn()
    let link
    vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function () {
      link = this
    })
    const blob = new Blob(['a;b'], { type: 'text/csv' })
    downloadBlob(blob, 'gutschriften-acme-2026-10.csv')
    expect(URL.createObjectURL).toHaveBeenCalledWith(blob)
    expect(link.getAttribute('download')).toBe('gutschriften-acme-2026-10.csv')
    expect(link.getAttribute('href')).toBe('blob:x')
    // Revoked on a timer, so the browser has started the download first.
    expect(URL.revokeObjectURL).not.toHaveBeenCalled()
    vi.runAllTimers()
    expect(URL.revokeObjectURL).toHaveBeenCalledWith('blob:x')
    expect(document.body.querySelector('a[download]')).toBeNull()
  })
})
