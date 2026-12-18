import { expect, test } from '@playwright/test'
import { openAs } from './helpers.js'
import { OIDC } from './ports.mjs'

test('logout clears the session and ends the issuer session', async ({ browser }) => {
  const page = await openAs(browser, 'admin', '/admin/overview')
  await expect(page.getByRole('heading', { name: 'Overview' })).toBeVisible()
  expect(await page.evaluate(() => sessionStorage.getItem('oidc.tokens'))).toBeTruthy()

  await page.getByRole('button', { name: 'Sign out' }).click()
  await expect(page).toHaveURL('/')
  await expect(page.getByRole('heading', { name: 'Partner program' })).toBeVisible()
  expect(await page.evaluate(() => sessionStorage.getItem('oidc.tokens'))).toBeNull()
  const logouts = await (await page.request.get(`${OIDC}/__logouts`)).json()
  expect(logouts.at(-1)).toMatchObject({
    id_token_hint: 'id.admin',
    post_logout_redirect_uri: `${new URL(page.url()).origin}/`,
  })
  await page.context().close()
})
