// SPDX-License-Identifier: AGPL-3.0-only

// The README's quick start, as a stranger would run it (docs/specs/R1.md,
// acceptance): CI's install job runs the README's own docker run line,
// waits for the container's health check to go green, then this opens the
// address and expects the setup wizard.
import { expect, test } from '@playwright/test'

const URL = process.env.SKIRL_QUICKSTART_URL ?? ''

test.skip(!URL, "CI's install job runs the README's docker run line and sets SKIRL_QUICKSTART_URL")

test('the setup wizard appears at the address', async ({ page }) => {
  await page.goto(URL)
  await expect(page.getByRole('heading', { name: 'Admin account', exact: true })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Create admin account' })).toBeVisible()
})
