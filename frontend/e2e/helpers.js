import { OIDC } from './ports.mjs'

/** Opens `path` in a fresh browser context, signed in as `user` through the mock OIDC server. */
export async function openAs(browser, user, path) {
  const context = await browser.newContext({ locale: 'en-US' })
  // The app defaults to German; the specs read English.
  await context.addInitScript(() => localStorage.setItem('aff-locale', 'en'))
  const page = await context.newPage()
  // The mock signs in whoever was named last, so name the user right before the redirect.
  await page.request.post(`${OIDC}/__user`, { data: { user } })
  await page.goto(path)
  return page
}
