import { test, expect } from '@playwright/test';
import AxeBuilder from '@axe-core/playwright';
import fs from 'node:fs';

// Opt-in disposable fixture E2E_ACCOUNT_ENTRY_FIXTURE: loginIdentifier,
// loginPassword (private synthetic account), expectedLanding (path). Provide
// fixture outside the repository; never include credentials in reports/artifacts.
const fixturePath = process.env.E2E_ACCOUNT_ENTRY_FIXTURE;
test.skip(!fixturePath, 'Requires isolated synthetic account-entry fixture.');
const fixture = fixturePath ? JSON.parse(fs.readFileSync(fixturePath, 'utf8')) : null;
test.use({ trace: 'off', screenshot: 'off', video: 'off' });

async function scan(browser, url, colorScheme) {
  const context = await browser.newContext({ colorScheme, viewport: { width: 320, height: 900 }, javaScriptEnabled: true });
  try {
    const page = await context.newPage();
    await page.goto(url);
    const result = await new AxeBuilder({ page }).analyze();
    expect(result.violations.filter(v => ['serious', 'critical'].includes(v.impact))).toEqual([]);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  } finally { await context.close(); }
}

for (const colorScheme of ['light', 'dark']) {
  test(`public account discovery and generic recovery, ${colorScheme}`, async ({ browser }) => {
    const context = await browser.newContext({ colorScheme, viewport: { width: 320, height: 900 }, javaScriptEnabled: false });
    try {
      const page = await context.newPage();
      await page.goto('/login');
      await expect(page.getByRole('heading', { name: 'Iniciar sessão' })).toBeVisible();
      await expect(page.locator('form[action="/login"] input[name="identifier"]')).toBeVisible();
      await expect(page.getByRole('link', { name: 'Criar conta MyCFCoimbra' })).toBeVisible();
      await scan(browser, page.url(), colorScheme);
      const recovery = page.getByRole('link', { name: 'Recuperar palavra-passe' });
      await recovery.focus(); await page.keyboard.press('Enter');
      await expect(page.getByRole('heading', { name: 'Recuperar palavra-passe' })).toBeVisible();
      await expect(page.getByText(/identificadores CFC de menores/)).toBeVisible();
      await scan(browser, page.url(), colorScheme);
      // Unknown synthetic address only; generic confirmation is not proof of email delivery.
      await page.getByLabel('Correio eletrónico', { exact: false }).fill('unknown-account-entry@example.test');
      await page.getByRole('button', { name: 'Enviar instruções' }).focus(); await page.keyboard.press('Enter');
      await expect(page.getByRole('heading', { name: 'Consulte o seu email' })).toBeVisible();
      await expect(page.getByText(/o envio for possível, poderá receber/)).toBeVisible();
      await scan(browser, page.url(), colorScheme);
      await page.goto('/verificar-email');
      await expect(page.getByRole('heading', { name: 'Não foi possível confirmar o email' })).toBeVisible();
      await expect(page.getByText(/link é inválido, já foi utilizado ou expirou/)).toBeVisible();
      await scan(browser, page.url(), colorScheme);
      await page.getByRole('link', { name: 'Iniciar sessão' }).focus(); await page.keyboard.press('Enter');
      await expect(page.getByRole('heading', { name: 'Iniciar sessão' })).toBeVisible();
    } finally { await context.close(); }
  });
}

test('synthetic account can sign in using the unchanged native form', async ({ browser }) => {
  const context = await browser.newContext({ javaScriptEnabled: false, viewport: { width: 320, height: 900 } });
  try {
    const page = await context.newPage();
    await page.goto('/login');
    await page.locator('#identifier').fill(fixture.loginIdentifier);
    await page.locator('#password').fill(fixture.loginPassword);
    await page.getByRole('button', { name: 'Iniciar sessão' }).focus(); await page.keyboard.press('Enter');
    await expect(page).toHaveURL(url => url.pathname === fixture.expectedLanding);
    await expect(page.locator('form[action="/login"]')).toHaveCount(0);
  } finally { await context.close(); }
});
