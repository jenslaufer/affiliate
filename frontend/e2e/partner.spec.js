import { expect, test } from '@playwright/test'
import { openAs } from './helpers.js'
import { OIDC } from './ports.mjs'

// The tests build on each other: partner1 applies, is approved, then fills in the details.
test.describe.configure({ mode: 'serial' })

test('partner applies, admin approves, partner sees link', async ({ browser }) => {
  const partner = await openAs(browser, 'partner1', '/apply')
  await partner.getByLabel('Your partner link').fill('partner-one')
  await partner.getByLabel(/I accept the partner terms/).check()
  await partner.getByRole('button', { name: 'Send application' }).click()
  await expect(partner.getByText('Application received')).toBeVisible()

  const admin = await openAs(browser, 'admin', '/admin/partners?status=applied')
  await admin.getByRole('link', { name: 'partner1@example.test' }).click()
  await admin.getByRole('button', { name: 'Approve' }).click()
  await expect(admin.getByRole('button', { name: 'Suspend' })).toBeVisible()

  await partner.goto('/links')
  await expect(partner.getByRole('heading', { name: 'Demo App' })).toBeVisible()
  await expect(partner.locator('input[value="https://demo.example.test/?via=partner-one"]')).toBeVisible()
  await partner.context().close()
  await admin.context().close()
})

test('partner fills payout and billing data', async ({ browser }) => {
  const page = await openAs(browser, 'partner1', '/settings')
  const warning = page.getByTestId('payout-warning')
  await expect(warning).toBeVisible()

  await page.getByLabel('Account holder').fill('Paula Partner')
  await page.getByLabel('IBAN').fill('DE89370400440532013000')
  await page.locator('form[data-form="payout"]').getByRole('button', { name: 'Save' }).click()
  await expect(page.getByText('Saved.').first()).toBeVisible()
  await expect(warning).toBeVisible() // billing is still missing

  await page.getByLabel('Legal name').fill('Paula Partner')
  await page.getByLabel(/^Address(?! line)/).fill('Weg 2')
  await page.getByLabel('Postal code').fill('20095')
  await page.getByLabel('City').fill('Hamburg')
  await page.getByLabel('Country').fill('de')
  await page.locator('form[data-form="billing"]').getByRole('button', { name: 'Save' }).click()
  await expect(warning).toBeHidden()
  await page.context().close()
})

test('visitor opens a product partner page, signs up and applies for it', async ({ browser }) => {
  const context = await browser.newContext({ locale: 'en-US' })
  await context.addInitScript(() => localStorage.setItem('aff-locale', 'en'))
  const page = await context.newPage()
  await page.request.post(`${OIDC}/__user`, { data: { user: 'visitor1' } })

  await page.goto('/p/demo')
  await expect(page.getByRole('heading', { name: 'Earn with Demo App' })).toBeVisible()
  await expect(page.getByText('Customers stay for years')).toBeVisible()
  await expect(page.getByText('30% commission on every payment, for as long as the customer pays')).toBeVisible()
  const cta = page.getByRole('button', { name: 'Become a partner' })
  // The brand colour arrives through :style under the CSP style-src 'self'; #0a7cff takes black text.
  await expect(cta).toHaveCSS('background-color', 'rgb(10, 124, 255)')
  await expect(cta).toHaveCSS('color', 'rgb(0, 0, 0)')

  await cta.click()
  await expect(page).toHaveURL('/apply?product=demo')
  await expect(page.getByText('Application for the partner program – Demo App')).toBeVisible()
  await expect(page.getByLabel('Your partner link')).toBeVisible()
  await context.close()
})

