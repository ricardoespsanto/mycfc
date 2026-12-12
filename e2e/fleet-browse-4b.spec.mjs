import { test, expect } from '@playwright/test';
import AxeBuilder from '@axe-core/playwright';
import fs from 'node:fs';

// Disposable fixture path E2E_FLEET_BROWSE_FIXTURE; JSON keys:
// adminStorageState, memberStorageState, coachStorageState, equipmentID,
// equipmentLabel, memberRepairEquipment. Seed a distinct equipment target;
// no credentials, mutation or private object URLs belong in this spec.
const fixturePath = process.env.E2E_FLEET_BROWSE_FIXTURE;
test.skip(!fixturePath, 'Requires isolated fleet browse fixture.');
const fixture = fixturePath ? JSON.parse(fs.readFileSync(fixturePath, 'utf8')) : null;

async function scan(browser, page, storageState, colorScheme) {
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  const scanContext = await browser.newContext({ storageState, colorScheme, viewport: { width: 320, height: 900 }, javaScriptEnabled: true });
  try {
    const scanned = await scanContext.newPage();
    await scanned.goto(page.url());
    const result = await new AxeBuilder({ page: scanned }).analyze();
    expect(result.violations.filter(v => ['serious', 'critical'].includes(v.impact))).toEqual([]);
    expect(await scanned.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  } finally { await scanContext.close(); }
}

for (const colorScheme of ['light', 'dark']) {
  test(`administrator inventory detail and member report entry, ${colorScheme}`, async ({ browser }) => {
    const admin = await browser.newContext({ storageState: fixture.adminStorageState, colorScheme, viewport: { width: 320, height: 900 }, javaScriptEnabled: false });
    const member = await browser.newContext({ storageState: fixture.memberStorageState, colorScheme, viewport: { width: 320, height: 900 }, javaScriptEnabled: false });
    try {
      const page = await admin.newPage();
      await page.goto('/admin/fleet#equipment-inventory');
      const row = page.locator('#equipment-' + fixture.equipmentID);
      await expect(row).toBeVisible();
      await expect(row).toContainText(fixture.equipmentLabel);
      await expect(row.getByRole('link', { name: 'Editar' })).toBeVisible();
      await scan(browser, page, fixture.adminStorageState, colorScheme);
      await row.getByRole('link', { name: 'Editar' }).focus(); await page.keyboard.press('Enter');
      await expect(page.getByRole('heading', { name: fixture.equipmentLabel, exact: true })).toBeVisible();
      await expect(page.getByRole('heading', { name: 'Histórico do equipamento' })).toBeVisible();
      await expect(page.getByRole('link', { name: 'Voltar à frota' })).toBeVisible();
      await page.getByRole('link', { name: 'Voltar à frota' }).focus(); await page.keyboard.press('Enter');
      await expect(row).toBeVisible();
      const report = await member.newPage();
      await report.goto('/fleet');
      await expect(report.getByRole('heading', { name: 'Avarias abertas' })).toBeVisible();
      await expect(report.getByRole('link', { name: 'Reportar avaria', exact: true })).toBeVisible();
      await scan(browser, report, fixture.memberStorageState, colorScheme);
      await report.getByRole('link', { name: 'Reportar avaria', exact: true }).focus(); await report.keyboard.press('Enter');
      await expect(report.locator('#repair-form')).toBeVisible();
      await expect(report.locator('#repair-form').getByLabel('Equipamento')).toBeVisible();
      await expect(report.locator('#repair-form')).toContainText(fixture.memberRepairEquipment);
      // No submission, repair-status, retirement, maintenance or upload mutation.
    } finally { await admin.close(); await member.close(); }
  });
}

test('member and coach cannot browse the admin inventory', async ({ browser }) => {
  for (const storageState of [fixture.memberStorageState, fixture.coachStorageState]) {
    const context = await browser.newContext({ storageState, javaScriptEnabled: false });
    try {
      const page = await context.newPage();
      const response = await page.goto('/admin/fleet');
      expect(response.status() !== 200 || new URL(page.url()).pathname !== '/admin/fleet').toBe(true);
      await expect(page.locator('#equipment-' + fixture.equipmentID)).toHaveCount(0);
    } finally { await context.close(); }
  }
});
