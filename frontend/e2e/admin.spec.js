import { expect, test } from '@playwright/test'
import { openAs } from './helpers.js'

test('admin runs payout preview with no entries shows empty state', async ({ browser }) => {
  const page = await openAs(browser, 'admin', '/admin/payout-run')
  await page.getByRole('button', { name: 'Preview' }).click()
  await expect(page.getByText('Nothing is created yet.')).toBeVisible()
  await expect(page.getByText('No payouts.')).toBeVisible()
  await expect(page.getByText('Nothing skipped.')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Create payouts' })).toBeVisible()
  await page.context().close()
})
