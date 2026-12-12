import { test, expect } from '@playwright/test';
import AxeBuilder from '@axe-core/playwright';
import fs from 'node:fs';

// E2E_GUARDIAN_PRESENTATION_FIXTURE: isolated adminStorageState, guardianStorageState,
// memberStorageState, relationReference (synthetic existing relation), handoffSubjectStorageState
// (existing eligible subject), handoffExpectedStatus (200 or 404/403 when closed),
// authorityExpectedStatus (200 or 404/403 when closed). No gate activation, invite,
// credentials, identity/verification policy, email delivery or guardian writes.
const fixturePath = process.env.E2E_GUARDIAN_PRESENTATION_FIXTURE;
test.skip(!fixturePath, 'Requires isolated existing guardian fixture.');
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
  test(`admin guardian tasks and subject boundary, ${colorScheme}`, async ({ browser }) => {
    const context = await browser.newContext({ storageState: fixture.adminStorageState, colorScheme, viewport: { width: 320, height: 900 }, javaScriptEnabled: false });
    try {
      const page = await context.newPage();
      const response = await page.goto('/admin/representacoes');
      expect(response.status()).toBe(fixture.authorityExpectedStatus);
      if (fixture.authorityExpectedStatus === 200) {
        await expect(page.getByRole('heading', { name: 'Verificação de representação' })).toBeVisible();
        await scan(browser, page.url(), fixture.adminStorageState, colorScheme);
        const detail = await page.goto(`/admin/representacoes/${fixture.relationReference}`);
        if (detail.status() === 200) {
          await expect(page.getByRole('heading', { name: 'Pessoa e estado do pedido' })).toBeVisible();
          await expect(page.getByText(fixture.relationReference, { exact: true })).toBeVisible();
          await scan(browser, page.url(), fixture.adminStorageState, colorScheme);
          await page.getByRole('link', { name: 'Fechar' }).focus(); await page.keyboard.press('Enter');
          await expect(page).toHaveURL(url => url.pathname === '/admin/representacoes');
        } else {
          expect([403, 404]).toContain(detail.status()); // closed/denied, not an empty successful review
        }
      } else {
        expect([403, 404]).toContain(response.status());
      }
      const handoff = await page.goto('/admin/transicoes-18');
      if (handoff.status() === 200) {
        await expect(page.getByRole('heading', { name: 'Transições aos 18 anos' })).toBeVisible();
        await scan(browser, page.url(), fixture.adminStorageState, colorScheme);
      } else { expect([403, 404]).toContain(handoff.status()); }
    } finally { await context.close(); }
  });
}

test('handoff subject and guardian/member admin denial remain read-only', async ({ browser }) => {
  const subject = await browser.newContext({ storageState: fixture.handoffSubjectStorageState, javaScriptEnabled: false, viewport: { width: 320, height: 900 } });
  try {
    const page = await subject.newPage();
    const response = await page.goto('/transicao-18');
    expect(response.status()).toBe(fixture.handoffExpectedStatus);
    if (response.status() === 200) {
      await expect(page.getByRole('heading', { name: 'Estado da transição' })).toBeVisible();
      await expect(page.getByRole('heading', { name: 'Etapas e acesso' })).toBeVisible();
      await scan(browser, page.url(), fixture.handoffSubjectStorageState, 'light');
      // Do not POST email or infer delivery from this GET.
    } else { expect([403, 404]).toContain(response.status()); }
  } finally { await subject.close(); }
  for (const storageState of [fixture.guardianStorageState, fixture.memberStorageState]) {
    const context = await browser.newContext({ storageState, javaScriptEnabled: false });
    try {
      const page = await context.newPage();
      const response = await page.goto(`/admin/representacoes/${fixture.relationReference}`);
      expect(response.status() !== 200 || new URL(page.url()).pathname !== `/admin/representacoes/${fixture.relationReference}`).toBe(true);
      await expect(page.getByRole('heading', { name: 'Decisão administrativa' })).toHaveCount(0);
    } finally { await context.close(); }
  }
});
