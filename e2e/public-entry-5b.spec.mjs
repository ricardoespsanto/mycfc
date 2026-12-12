import { test, expect } from '@playwright/test';
import AxeBuilder from '@axe-core/playwright';

// Opt-in against the isolated local app. No signup POST, external club link,
// personal data or legal-document mutation is performed.
test.skip(process.env.E2E_PUBLIC_ENTRY !== '1', 'Requires isolated public-entry fixture.');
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
  test(`public landing, registration and legal read, ${colorScheme}`, async ({ browser }) => {
    const context = await browser.newContext({ colorScheme, viewport: { width: 320, height: 900 }, javaScriptEnabled: false });
    try {
      const page = await context.newPage();
      await page.goto('/');
      await expect(page.getByRole('navigation', { name: 'Acesso ao MyCFCoimbra' })).toBeVisible();
      await expect(page.getByRole('navigation', { name: 'Acesso ao MyCFCoimbra' }).getByRole('link', { name: 'Iniciar sessão' })).toBeVisible();
      await scan(browser, page.url(), colorScheme);
      const register = page.getByRole('navigation', { name: 'Acesso ao MyCFCoimbra' }).getByRole('link', { name: 'Criar conta MyCFCoimbra' });
      await register.focus(); await page.keyboard.press('Enter');
      await expect(page.getByRole('heading', { name: 'Criar conta' })).toBeVisible();
      await expect(page.getByRole('heading', { name: 'Dados da conta' })).toBeVisible();
      await expect(page.getByRole('heading', { name: 'Termos e privacidade' })).toBeVisible();
      await expect(page.locator('input[name="accept_terms"]')).not.toBeChecked();
      await expect(page.getByText(/autorização de imagem.*facultativa/)).toBeVisible();
      await scan(browser, page.url(), colorScheme);
      const terms = page.getByRole('link', { name: 'termos gerais', exact: true });
      const target = await terms.getAttribute('href');
      await terms.focus(); await page.keyboard.press('Enter');
      await expect(page).toHaveURL(url => url.pathname === target);
      await expect(page.getByRole('article', { name: /termos gerais/i })).toBeVisible();
      await expect(page.getByText('Identificador da versão:')).toBeVisible();
      await scan(browser, page.url(), colorScheme);
      await page.goBack();
      await expect(page.locator('input[name="accept_terms"]')).not.toBeChecked();
      await expect(page.getByRole('main').getByRole('link', { name: 'Política de privacidade', exact: true })).toBeVisible();
      await expect(page.getByRole('link', { name: 'autorização de imagem' })).toBeVisible();
      // No submission or implicit consent; read-only discovery and native Back.
    } finally { await context.close(); }
  });
}
