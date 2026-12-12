import { test, expect } from '@playwright/test';
import AxeBuilder from '@axe-core/playwright';
import fs from 'node:fs';

// E2E_MEMBER_DAILY_FIXTURE: isolated memberStorageState, guardianStorageState
// (guardian-only, no own programme grant), adminStorageState, dashboardPath,
// sessionHeading, eventID and eventTitle. Seed an authorized member session
// with an existing published private prescription and a completed competition.
// No credentials, provider tokens or real result/media URLs belong here.
const fixturePath = process.env.E2E_MEMBER_DAILY_FIXTURE;
test.skip(!fixturePath, 'Requires isolated member daily fixture.');
const fixture = fixturePath ? JSON.parse(fs.readFileSync(fixturePath, 'utf8')) : null;
test.use({ trace: 'off', screenshot: 'off', video: 'off' });

async function scan(browser, url, storageState, colorScheme) {
  const context = await browser.newContext({ storageState, colorScheme, viewport: { width: 320, height: 900 }, javaScriptEnabled: true });
  try {
    const page = await context.newPage();
    await page.goto(url);
    const result = await new AxeBuilder({ page }).analyze();
    expect(result.violations.filter(v => ['serious', 'critical'].includes(v.impact))).toEqual([]);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  } finally { await context.close(); }
}

for (const colorScheme of ['light', 'dark']) {
  test(`member programme → legacy training read and Back, ${colorScheme}`, async ({ browser }) => {
    const context = await browser.newContext({ storageState: fixture.memberStorageState, colorScheme, viewport: { width: 320, height: 900 }, javaScriptEnabled: false });
    try {
      const page = await context.newPage();
      await page.goto(fixture.dashboardPath);
      await expect(page.getByRole('link', { name: 'Ver treinos' })).toBeVisible();
      await scan(browser, page.url(), fixture.memberStorageState, colorScheme);
      await page.getByRole('link', { name: 'Ver treinos' }).focus(); await page.keyboard.press('Enter');
      await expect(page.getByRole('heading', { name: 'As minhas sessões' })).toBeVisible();
      const row = page.locator('li.record-item').filter({ has: page.getByRole('heading', { name: fixture.sessionHeading, exact: true }) });
      await expect(row).toBeVisible();
      await expect(row.getByRole('link', { name: 'Abrir prescrição publicada' })).toBeVisible();
      await expect(page.getByRole('region', { name: /Calendário de treinos/ })).toBeVisible();
      await scan(browser, page.url(), fixture.memberStorageState, colorScheme);
      await row.getByRole('link', { name: 'Abrir prescrição publicada' }).focus(); await page.keyboard.press('Enter');
      await expect(page.locator('main')).toContainText(/prescriç/i);
      await page.goBack();
      await expect(row).toBeVisible();
      // Do not POST legacy outcome, inferred attendance or feedback.
    } finally { await context.close(); }
  });
}

test('guardian-only programme refusal and administrator result-link review are read-only', async ({ browser }) => {
  const guardian = await browser.newContext({ storageState: fixture.guardianStorageState, javaScriptEnabled: false });
  const admin = await browser.newContext({ storageState: fixture.adminStorageState, viewport: { width: 320, height: 900 }, javaScriptEnabled: false });
  try {
    const denied = await guardian.newPage();
    const response = await denied.goto(fixture.dashboardPath);
    expect(response.status() !== 200 || new URL(denied.url()).pathname !== fixture.dashboardPath).toBe(true);
    await expect(denied.getByRole('heading', { name: fixture.sessionHeading, exact: true })).toHaveCount(0);
    const page = await admin.newPage();
    await page.goto(`/admin/eventos/${fixture.eventID}/resultados`);
    await expect(page.getByRole('heading', { name: 'Gerir ligação de resultados' })).toBeVisible();
    await expect(page.getByText(fixture.eventTitle, { exact: true })).toBeVisible();
    await expect(page.getByLabel('Ligação para os resultados oficiais (opcional)')).toBeVisible();
    await expect(page.getByText(/resultados não são copiados/)).toBeVisible();
    await scan(browser, page.url(), fixture.adminStorageState, 'light');
    await page.getByRole('link', { name: 'Voltar ao evento' }).focus(); await page.keyboard.press('Enter');
    await expect(page).toHaveURL(url => url.pathname === `/admin/eventos/${fixture.eventID}`);
    // The existing external FPC URL is not fetched or changed.
  } finally { await guardian.close(); await admin.close(); }
});
