import { describe, it, expect } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { useMeStore } from '../../stores/me.js'
import en from '../../locales/en.json'
import StatusView from './StatusView.vue'

function mountWith(status) {
  const pinia = createPinia()
  setActivePinia(pinia)
  useMeStore().me = { partner: { status }, is_admin: false, current_terms_version: 'v1' }
  return mount(StatusView, { global: { plugins: [pinia] } })
}

describe('StatusView', () => {
  it.each(['applied', 'rejected', 'suspended'])('has its own text for %s', (status) => {
    const wrapper = mountWith(status)
    expect(wrapper.text()).toContain(en.status[status].text)
    for (const other of ['applied', 'rejected', 'suspended'].filter((s) => s !== status)) {
      expect(wrapper.text()).not.toContain(en.status[other].text)
    }
  })

  it('does not offer a new application when rejected', () => {
    expect(mountWith('rejected').find('a, button').exists()).toBe(false)
  })
})
