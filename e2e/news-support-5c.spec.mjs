import { test, expect } from '@playwright/test';
import AxeBuilder from '@axe-core/playwright';
import fs from 'node:fs';

// E2E_NEWS_SUPPORT_FIXTURE: isolated existing adminStorageState/memberStorageState,
// newsTitle/newsAction ('publish' or 'expire'), albumTitle and suggestionSubject.
// The disposable fixture must already have Suggestions enabled and the member
// authorized to browse the synthetic private album. No credentials or media URLs.
const fixturePath = process.env.E2E_NEWS_SUPPORT_FIXTURE;
test.skip(!fixturePath, 'Requires isolated synthetic news/support fixture.');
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
  test(`scoped news and private album browse, ${colorScheme}`, async ({ browser }) => {
    const admin = await browser.newContext({ storageState: fixture.adminStorageState, colorScheme, viewport: { width: 320, height: 900 }, javaScriptEnabled: false });
    const member = await browser.newContext({ storageState: fixture.memberStorageState, colorScheme, viewport: { width: 320, height: 900 }, javaScriptEnabled: false });
    try {
      const page = await admin.newPage();
      await page.goto('/admin/noticias');
      const row = page.locator('.record-item').filter({ hasText: fixture.newsTitle });
      await expect(row).toBeVisible();
      await expect(row).toContainText('Publicação definida para');
      await scan(browser, page.url(), fixture.adminStorageState, colorScheme);
      await row.getByRole('link', { name: fixture.newsAction === 'expire' ? 'Expirar' : 'Publicar' }).focus(); await page.keyboard.press('Enter');
      await expect(page.getByRole('heading', { name: fixture.newsAction === 'expire' ? 'Expirar notícia' : 'Publicar notícia' })).toBeVisible();
      await expect(page.getByText(fixture.newsTitle, { exact: true }).first()).toBeVisible();
      await page.getByRole('link', { name: /voltar|cancelar|fechar/i }).first().focus(); await page.keyboard.press('Enter');
      await expect(row).toBeVisible();
      const albums = await member.newPage();
      await albums.goto('/albuns');
      const link = albums.getByRole('link', { name: fixture.albumTitle, exact: true });
      await expect(link).toBeVisible();
      await scan(browser, albums.url(), fixture.memberStorageState, colorScheme);
      await link.focus(); await albums.keyboard.press('Enter');
      await expect(albums.getByRole('heading', { name: fixture.albumTitle, exact: true })).toBeVisible();
      await expect(albums.getByText('Nenhuma fotografia publicada')).toBeVisible();
      await expect(albums.getByRole('link', { name: 'Arquivar álbum' })).toHaveCount(0);
      await scan(browser, albums.url(), fixture.memberStorageState, colorScheme);
      await albums.getByRole('link', { name: 'Voltar aos álbuns' }).focus(); await albums.keyboard.press('Enter');
      await expect(link).toBeVisible();
    } finally { await admin.close(); await member.close(); }
  });
}

test('member suggestion and staff denial are read-only native tasks', async ({ browser }) => {
  const context = await browser.newContext({ storageState: fixture.memberStorageState, viewport: { width: 320, height: 900 }, javaScriptEnabled: false });
  try {
    const page = await context.newPage();
    await page.goto('/sugestoes');
    await expect(page.getByText(fixture.suggestionSubject, { exact: true })).toBeVisible();
    await expect(page.getByRole('link', { name: 'Nova sugestão' })).toBeVisible();
    await page.getByRole('link', { name: 'Nova sugestão' }).focus(); await page.keyboard.press('Enter');
    await expect(page.locator('#nova-sugestao').getByLabel('Categoria')).toBeVisible();
    await expect(page.locator('#nova-sugestao')).toContainText('visível apenas para si');
    const response = await page.goto('/admin/sugestoes');
    expect(response.status() !== 200 || new URL(page.url()).pathname !== '/admin/sugestoes').toBe(true);
    await expect(page.getByRole('button', { name: 'Guardar triagem' })).toHaveCount(0);
    // No publish, archive, signup, suggestion submission or triage mutation.
  } finally { await context.close(); }
});
