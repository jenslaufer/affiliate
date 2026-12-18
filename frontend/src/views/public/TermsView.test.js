import { describe, it, expect, afterEach } from 'vitest'
import { mount } from '@vue/test-utils'
import { testI18n } from '../../test/i18n.js'
import { routes } from '../../router/index.js'
import de from '../../locales/de.json'
import TermsView from './TermsView.vue'
import { loadProgram } from '../../program.js'

const useProgram = (program) => loadProgram(async () => ({ ok: true, json: async () => program }))

describe('TermsView', () => {
  afterEach(() => loadProgram(async () => ({ ok: false })))

  it.each(['de', 'en'])('renders title, version and every section (%s)', (locale) => {
    const i18n = testI18n(locale)
    const wrapper = mount(TermsView, { global: { plugins: [i18n] } })
    const { t } = i18n.global
    expect(wrapper.get('h1').text()).toBe(t('terms.title'))
    expect(wrapper.text()).toContain('2026-11-24')
    const messages = i18n.global.getLocaleMessage(locale).terms.sections
    expect(messages.length).toBe(de.terms.sections.length)
    const headings = wrapper.findAll('h2').map((h) => h.text())
    expect(headings).toEqual(messages.map((s) => s.heading))
    expect(wrapper.findAll('section p').length).toBe(messages.reduce((n, s) => n + s.paragraphs.length, 0))
  })

  it('marks the English text as a courtesy translation', () => {
    const wrapper = mount(TermsView, { global: { plugins: [testI18n('en')] } })
    expect(wrapper.text()).toContain('German version of these terms prevails')
  })

  it('is a public route', () => {
    expect(routes.find((r) => r.path === '/terms').meta.public).toBe(true)
  })

  it("shows the program's own terms text and version when it sets one", async () => {
    await useProgram({ slug: 'otherapp', terms_version: '2027-01-01', terms_text: 'First clause.\n\nSecond clause.', branding: {} })
    const wrapper = mount(TermsView, { global: { plugins: [testI18n('de')] } })
    expect(wrapper.text()).toContain('2027-01-01')
    expect(wrapper.text()).not.toContain('2026-11-24')
    expect(wrapper.findAll('h2')).toHaveLength(0)
    expect(wrapper.findAll('section p').map((p) => p.text())).toEqual(['First clause.', 'Second clause.'])
  })

  it('keeps the built-in terms for a program without terms text', async () => {
    await useProgram({ slug: 'solytics', terms_version: '2026-11-24', branding: {} })
    const wrapper = mount(TermsView, { global: { plugins: [testI18n('de')] } })
    expect(wrapper.findAll('h2').length).toBe(de.terms.sections.length)
  })
})
