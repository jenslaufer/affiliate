import { describe, it, expect } from 'vitest'
import { mount } from '@vue/test-utils'
import { routes } from '../../router/index.js'
import NotFoundView from './NotFoundView.vue'

describe('NotFoundView', () => {
  it('tells the user the page is missing and links home', () => {
    const w = mount(NotFoundView, { global: { stubs: { RouterLink: { props: ['to'], template: '<a :href="to"><slot /></a>' } } } })
    expect(w.text()).toContain('Page not found')
    expect(w.get('a').attributes('href')).toBe('/')
  })

  it('is the public catch-all route, last in the table', () => {
    const last = routes.at(-1)
    expect(last.path).toBe('/:pathMatch(.*)*')
    expect(last.meta.public).toBe(true)
  })
})
