import { test, expect } from '@playwright/test';
import AxeBuilder from '@axe-core/playwright';
import fs from 'node:fs';

// Opt-in disposable fixture only. E2E_ADMIN_COLLECTION_FIXTURE points to JSON
// with adminStorageState, memberStorageState, coachStorageState, memberName,
// memberID, memberQuery, seasonName and seasonID. Do not include credentials.
const path = process.env.E2E_ADMIN_COLLECTION_FIXTURE;
test.skip(!path, 'Requires isolated administrator/member/coach collection fixture.');
const fixture = path ? JSON.parse(fs.readFileSync(path, 'utf8')) : null;

async function scan(browser, page, storageState, colorScheme) {
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  const context = await browser.newContext({ storageState, colorScheme, viewport: { width: 320, height: 900 }, javaScriptEnabled: true });
  try {
    const scanPage = await context.newPage();
    await scanPage.goto(page.url());
    const result = await new AxeBuilder({ page: scanPage }).analyze();
    expect(result.violations.filter(v => ['serious', 'critical'].includes(v.impact))).toEqual([]);
    expect(await scanPage.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  } finally { await context.close(); }
}

for (const colorScheme of ['light', 'dark']) {
  test(`administrator collection discovery and native back, ${colorScheme}`, async ({ browser }) => {
    const context = await browser.newContext({ storageState: fixture.adminStorageState, colorScheme, viewport: { width: 320, height: 900 }, javaScriptEnabled: false });
    try {
      const page = await context.newPage();
      await page.goto('/admin/membros?q=' + encodeURIComponent(fixture.memberQuery));
      await expect(page.getByRole('search')).toBeVisible();
      const row = page.locator('tr#member-' + fixture.memberID);
      await expect(row).toBeVisible();
      await expect(row.getByRole('link')).toHaveCount(1);
      await expect(row).toContainText(fixture.memberName);
      await scan(browser, page, fixture.adminStorageState, colorScheme);
      await row.getByRole('link').focus(); await page.keyboard.press('Enter');
      await expect(page.getByRole('heading', { name: fixture.memberName, exact: true })).toBeVisible();
      await expect(page.getByRole('link', { name: 'Voltar aos membros' })).toBeVisible();
      await page.getByRole('link', { name: 'Voltar aos membros' }).focus(); await page.keyboard.press('Enter');
      await expect(row).toBeVisible();
      await page.goto('/admin/epocas');
      const season = page.getByRole('list', { name: 'Épocas do clube' }).getByRole('link', { name: fixture.seasonName, exact: true });
      await expect(season).toBeVisible();
      await expect(season).toHaveAttribute('href', new RegExp(`/admin/epocas/${fixture.seasonID}/selecionar`));
      await scan(browser, page, fixture.adminStorageState, colorScheme);
      await season.focus(); await page.keyboard.press('Enter');
      await expect(page.getByRole('heading', { name: 'Época a selecionar' })).toBeVisible();
      await expect(page.getByRole('button', { name: 'Pré-visualizar alteração' })).toBeVisible();
      // Discovery only: do not submit a season selection in this spec.
    } finally { await context.close(); }
  });
}

test('member and coach cannot open administrator collections', async ({ browser }) => {
  for (const storageState of [fixture.memberStorageState, fixture.coachStorageState]) {
    const context = await browser.newContext({ storageState, javaScriptEnabled: false });
    try {
      const page = await context.newPage();
      for (const route of ['/admin/membros', '/admin/epocas']) {
        const response = await page.goto(route);
        expect(response.status() !== 200 || !new URL(page.url()).pathname.startsWith(route)).toBe(true);
        await expect(page.getByText(fixture.memberName, { exact: true })).toHaveCount(0);
      }
    } finally { await context.close(); }
  }
});
