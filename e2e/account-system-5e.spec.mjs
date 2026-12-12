import { test, expect } from '@playwright/test';
import AxeBuilder from '@axe-core/playwright';
import fs from 'node:fs';

// E2E_ACCOUNT_SYSTEM_FIXTURE: normal isolated adminStorageState,
// memberStorageState, guardianStorageState. Existing integration unavailable
// is valid; do not enable Polar or change feature modes to make this pass.
const fixturePath = process.env.E2E_ACCOUNT_SYSTEM_FIXTURE;
test.skip(!fixturePath, 'Requires isolated normal account/system fixture.');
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
  test(`own profile → optional Polar state → Back, ${colorScheme}`, async ({ browser }) => {
    const context = await browser.newContext({ storageState: fixture.memberStorageState, colorScheme, viewport: { width: 320, height: 900 }, javaScriptEnabled: false });
    try {
      const page = await context.newPage();
      await page.goto('/perfil');
      const more = page.getByText('Mais opções do perfil', { exact: true });
      await more.focus(); await page.keyboard.press('Enter');
      const link = page.getByRole('link', { name: 'Polar Flow', exact: true });
      await expect(link).toBeVisible();
      await link.focus(); await page.keyboard.press('Enter');
      await expect(page).toHaveURL(url => url.pathname === '/perfil/integracoes/polar');
      await expect(page.getByRole('heading', { name: 'Ligação Polar' })).toBeVisible();
      await expect(page.locator('main')).toContainText(/Indisponível|Não ligada|Ligada/);
      await scan(browser, page.url(), fixture.memberStorageState, colorScheme);
      await page.getByRole('link', { name: 'Voltar ao perfil' }).focus(); await page.keyboard.press('Enter');
      await expect(page).toHaveURL(url => url.pathname === '/perfil');
      // Never POST connect, sync or disconnect, or call the external provider.
    } finally { await context.close(); }
  });
}

test('admin reads system version/configuration; ordinary member denied', async ({ browser }) => {
  const admin = await browser.newContext({ storageState: fixture.adminStorageState, javaScriptEnabled: false, viewport: { width: 320, height: 900 } });
  const member = await browser.newContext({ storageState: fixture.memberStorageState, javaScriptEnabled: false });
  const guardian = await browser.newContext({ storageState: fixture.guardianStorageState, javaScriptEnabled: false });
  try {
    const page = await admin.newPage();
    const response = await page.goto('/admin/sistema');
    expect(response.status()).toBe(200);
    await expect(page.getByRole('heading', { name: 'Estado da versão' })).toBeVisible();
    await expect(page.getByRole('heading', { name: 'Configuração de funcionalidades' })).toBeVisible();
    await expect(page.getByText(/não instala nem publica alterações/)).toBeVisible();
    await expect(page.locator('main')).toContainText(/Em execução/);
    await scan(browser, page.url(), fixture.adminStorageState, 'light');
    for (const context of [member, guardian]) {
      const denied = await context.newPage();
      const result = await denied.goto('/admin/sistema');
      expect(result.status() !== 200 || new URL(denied.url()).pathname !== '/admin/sistema').toBe(true);
      await expect(denied.getByRole('heading', { name: 'Configuração de funcionalidades' })).toHaveCount(0);
    }
    // No POST feature-mode save, compare-and-swap mutation or release action.
  } finally { await admin.close(); await member.close(); await guardian.close(); }
});
