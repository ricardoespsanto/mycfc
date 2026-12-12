import { test, expect } from '@playwright/test';
import AxeBuilder from '@axe-core/playwright';
import fs from 'node:fs';

// E2E_UI_REFERENCE_FIXTURE: existing normal coachStorageState and memberStorageState,
// scoped coachSessionID and coachSessionTitle; no new group, policy, flag or
// published prescription is required. All routed checks are GET/read-only.
const fixturePath = process.env.E2E_UI_REFERENCE_FIXTURE;
test.skip(!fixturePath, 'Requires isolated normal reference fixture.');
const fixture = fixturePath ? JSON.parse(fs.readFileSync(fixturePath, 'utf8')) : null;
test.use({ trace: 'off', screenshot: 'off', video: 'off' });

async function scan(browser, url, storageState, colorScheme) {
  const options = { colorScheme, viewport: { width: 320, height: 900 }, javaScriptEnabled: true };
  if (storageState) options.storageState = storageState;
  const context = await browser.newContext(options);
  try {
    const page = await context.newPage();
    await page.goto(url);
    const result = await new AxeBuilder({ page }).analyze();
    expect(result.violations.filter(v => ['serious', 'critical'].includes(v.impact))).toEqual([]);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  } finally { await context.close(); }
}

for (const colorScheme of ['light', 'dark']) {
  test(`reference calendar and coach session read/Back, ${colorScheme}`, async ({ browser }) => {
    const member = await browser.newContext({ storageState: fixture.memberStorageState, colorScheme, viewport: { width: 320, height: 900 }, javaScriptEnabled: false });
    const coach = await browser.newContext({ storageState: fixture.coachStorageState, colorScheme, viewport: { width: 320, height: 900 }, javaScriptEnabled: false });
    try {
      const events = await member.newPage();
      const eventsResponse = await events.goto('/events');
      expect(eventsResponse.status()).toBe(200);
      const summary = events.locator('details.event-calendar-disclosure summary');
      await expect(summary).toBeVisible();
      await summary.focus(); await events.keyboard.press('Enter');
      await expect(events.getByRole('region', { name: /Calendário de eventos/ })).toBeVisible();
      await scan(browser, events.url(), fixture.memberStorageState, colorScheme);
      const session = await coach.newPage();
      const sessionURL = `/admin/treinos/estruturados/sessoes/${fixture.coachSessionID}`;
      const response = await session.goto(sessionURL);
      expect(response.status()).toBe(200);
      await expect(session.getByRole('heading', { name: fixture.coachSessionTitle, exact: true, level: 1 })).toBeVisible();
      await expect(session.getByRole('heading', { name: 'Publicação da semana' })).toBeVisible();
      await expect(session.getByRole('heading', { name: 'Conteúdo base da sessão' })).toBeVisible();
      await scan(browser, session.url(), fixture.coachStorageState, colorScheme);
      await session.getByRole('link', { name: 'Fechar' }).focus(); await session.keyboard.press('Enter');
      await expect(session).not.toHaveURL(url => url.pathname === sessionURL);
      // No coach note, attendance, announcement, draft or publication POST.
    } finally { await member.close(); await coach.close(); }
  });
}

test('safe signed-out 404 and authenticated denied route navigation', async ({ browser }) => {
  const anonymous = await browser.newContext({ viewport: { width: 320, height: 900 }, colorScheme: 'light', javaScriptEnabled: false });
  const member = await browser.newContext({ storageState: fixture.memberStorageState, viewport: { width: 320, height: 900 }, colorScheme: 'dark', javaScriptEnabled: false });
  try {
    const missing = await anonymous.newPage();
    const missingResponse = await missing.goto('/pagina-inexistente-ui-referencia');
    expect(missingResponse.status()).toBe(404);
    await expect(missing.getByRole('heading', { name: 'Página não encontrada' })).toBeVisible();
    await scan(browser, missing.url(), null, 'light');
    await missing.getByRole('link', { name: 'Ir para o início' }).focus(); await missing.keyboard.press('Enter');
    await expect(missing).toHaveURL(url => url.pathname === '/');
    const denied = await member.newPage();
    const deniedResponse = await denied.goto('/admin/sistema');
    expect(deniedResponse.status()).toBe(403);
    await expect(denied.getByRole('heading', { name: 'Acesso recusado' })).toBeVisible();
    await expect(denied.getByRole('heading', { name: 'Configuração de funcionalidades' })).toHaveCount(0);
    await scan(browser, denied.url(), fixture.memberStorageState, 'dark');
    await denied.getByRole('link', { name: 'Voltar a Hoje' }).focus(); await denied.keyboard.press('Enter');
    await expect(denied).toHaveURL(url => url.pathname === '/today');
    // Do not induce a real 500/501, write a record or alter actor privileges.
  } finally { await anonymous.close(); await member.close(); }
});
