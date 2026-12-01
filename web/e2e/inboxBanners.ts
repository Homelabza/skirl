// SPDX-License-Identifier: AGPL-3.0-only

// The inbox's two banners, both shown on the layout test's Skirl: Setup, for
// an admin while setup is not finished, and Notifications, for a browser
// that does not get them yet. Their buttons are checked as every row's are
// (alikeChecks.ts: "Dismiss" was a ghost button beside the outlined
// "Continue setup" and "Set up") and their boundaries as every control's
// (contrastChecks.ts); this says that there was something to check.

import { expect, type Page } from '@playwright/test'

export async function bannersShown(page: Page): Promise<void> {
  for (const name of ['Setup', 'Notifications']) await expect(page.getByRole('region', { name, exact: true }), `the inbox's ${name} banner`).toBeVisible()
}
