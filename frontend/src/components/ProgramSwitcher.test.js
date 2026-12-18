import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'

const { programs, selected, setSelected, ensurePrograms } = await vi.hoisted(async () => {
  const { ref } = await import('vue')
  return { programs: ref([]), selected: ref(''), setSelected: vi.fn(), ensurePrograms: vi.fn(() => Promise.resolve([])) }
})
vi.mock('../stores/programFilter.js', () => ({ programs, selected, setSelected, ensurePrograms }))
import ProgramSwitcher from './ProgramSwitcher.vue'

beforeEach(() => {
  vi.clearAllMocks()
  programs.value = []
  selected.value = ''
})

describe('ProgramSwitcher', () => {
  it('loads the program list on mount', async () => {
    mount(ProgramSwitcher)
    await flushPromises()
    expect(ensurePrograms).toHaveBeenCalledOnce()
  })

  it('stays hidden for a single-program instance', async () => {
    programs.value = [{ id: 'a', slug: 'acme', name: 'Acme' }]
    const w = mount(ProgramSwitcher)
    await flushPromises()
    expect(w.find('select').exists()).toBe(false)
  })

  it('offers all programs plus "all" and selects on change', async () => {
    programs.value = [{ id: 'a', slug: 'acme', name: 'Acme' }, { id: 'b', slug: 'bext', name: 'Bext' }]
    const w = mount(ProgramSwitcher)
    await flushPromises()
    const options = w.findAll('option').map((o) => o.text())
    expect(options).toEqual(['All programs', 'Acme', 'Bext'])
    await w.get('select').setValue('bext')
    expect(setSelected).toHaveBeenCalledWith('bext')
  })
})
