import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { useToastStore } from '../stores/toast.js'
import MoneyCell from './MoneyCell.vue'
import StatusChip from './StatusChip.vue'
import CopyField from './CopyField.vue'

beforeEach(() => setActivePinia(createPinia()))

describe('MoneyCell', () => {
  it('formats minor units', () => {
    const w = mount(MoneyCell, { props: { money: { amount: 123456, currency: 'eur' } } })
    expect(w.text()).toBe('€1,234.56')
    expect(w.classes()).not.toContain('text-danger')
  })

  it('renders negative amounts in the danger token', () => {
    const w = mount(MoneyCell, { props: { money: { amount: -500, currency: 'eur' } } })
    expect(w.text()).toContain('5.00')
    expect(w.classes()).toContain('text-danger')
  })
})

describe('StatusChip', () => {
  it.each([
    ['pending', 'neutral'],
    ['payable', 'success'],
    ['in_payout', 'warning'],
    ['paid', 'success'],
    ['blocked', 'danger'],
  ])('maps %s to the %s badge', (status, tone) => {
    const w = mount(StatusChip, { props: { status } })
    expect(w.get('[data-tone]').attributes('data-tone')).toBe(tone)
    expect(w.text().length).toBeGreaterThan(0)
  })
})

describe('CopyField', () => {
  it('copies the value and shows a toast', async () => {
    const writeText = vi.fn().mockResolvedValue()
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
    const pinia = createPinia()
    setActivePinia(pinia)
    const w = mount(CopyField, { props: { value: 'https://x.test/?via=a', label: 'Link' }, global: { plugins: [pinia] } })
    expect(w.get('input').element.value).toBe('https://x.test/?via=a')
    await w.get('button').trigger('click')
    await flushPromises()
    expect(writeText).toHaveBeenCalledWith('https://x.test/?via=a')
    expect(useToastStore().toasts[0].type).toBe('success')
  })
})
