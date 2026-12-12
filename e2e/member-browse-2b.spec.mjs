import { test, expect } from '@playwright/test';
import AxeBuilder from '@axe-core/playwright';
import fs from 'node:fs';

// Opt-in against a disposable authenticated fixture. No credentials in this spec.
// JSON path: E2E_MEMBER_BROWSE_FIXTURE, with memberStorageState,
// guardianStorageState, memberAnnouncementTitle, memberEventTitle,
// guardianEventTitle, guardianSubjectName and guardianSubjectID. Prepare both accounts, a visible
// notice, a member event and a current-authority guardian event in the runner.
const fixturePath = process.env.E2E_MEMBER_BROWSE_FIXTURE;
test.skip(!fixturePath, 'Requires isolated member/guardian browse fixture.');
const fixture = fixturePath ? JSON.parse(fs.readFileSync(fixturePath, 'utf8')) : null;

async function width(page) {
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
}
async function axeAndWidth(browser, sourcePage, storageState, colorScheme, openMonth = false) {
  const scanContext = await browser.newContext({ storageState, viewport: { width: 320, height: 900 }, colorScheme, javaScriptEnabled: true });
  try {
    const scanPage = await scanContext.newPage();
    await scanPage.goto(sourcePage.url());
    if (openMonth) await scanPage.locator('.event-calendar-disclosure summary').click();
    const result = await new AxeBuilder({ page: scanPage }).analyze();
    expect(result.violations.filter(v => ['serious', 'critical'].includes(v.impact))).toEqual([]);
    await width(scanPage);
  } finally { await scanContext.close(); }
  await width(sourcePage);
}

for (const colorScheme of ['light', 'dark']) {
  test(`member notices and events stay navigable at 320px, ${colorScheme}`, async ({ browser }) => {
    const context = await browser.newContext({ storageState: fixture.memberStorageState, viewport: { width: 320, height: 900 }, colorScheme, javaScriptEnabled: false });
    try {
      const page = await context.newPage();
      await page.goto('/announcements');
      await expect(page.getByRole('heading', { name: 'Avisos', exact: true })).toBeVisible();
      const notice = page.getByRole('link', { name: fixture.memberAnnouncementTitle, exact: true });
      await expect(notice).toBeVisible();
      await axeAndWidth(browser, page, fixture.memberStorageState, colorScheme);
      await notice.focus(); await page.keyboard.press('Enter');
      await expect(page.getByRole('region', { name: 'Mensagem do aviso' })).toBeVisible();
      await expect(page.getByRole('link', { name: 'Voltar ao início' })).toHaveAttribute('href', '/today');
      await axeAndWidth(browser, page, fixture.memberStorageState, colorScheme);
      await page.goto('/events');
      await expect(page.getByRole('navigation', { name: 'Período dos eventos' })).toBeVisible();
      const month = page.locator('.event-calendar-disclosure');
      await expect(month).not.toHaveAttribute('open', '');
      await month.locator('summary').focus(); await page.keyboard.press('Enter');
      await expect(month).toHaveAttribute('open', '');
      await expect(month.getByRole('region', { name: /Calendário de eventos/ })).toBeVisible();
      const event = page.locator('.collection-list').getByRole('link', { name: fixture.memberEventTitle, exact: true });
      await expect(event).toBeVisible();
      await axeAndWidth(browser, page, fixture.memberStorageState, colorScheme, true);
      await event.focus(); await page.keyboard.press('Enter');
      await expect(page.getByRole('heading', { name: fixture.memberEventTitle })).toBeVisible();
      await expect(page.getByRole('link', { name: 'Voltar aos eventos' })).toBeVisible();
      await axeAndWidth(browser, page, fixture.memberStorageState, colorScheme);
    } finally { await context.close(); }
  });
}

test('current guardian event subject remains visible and read-only fallback works', async ({ browser }) => {
  const context = await browser.newContext({ storageState: fixture.guardianStorageState, viewport: { width: 320, height: 900 }, colorScheme: 'dark', javaScriptEnabled: false });
  try {
    const page = await context.newPage();
    await page.goto('/events');
    await page.locator('.collection-list').getByRole('link', { name: fixture.guardianEventTitle, exact: true }).click();
    const chooser = page.locator('.event-subject-disclosure');
    await expect(chooser).toBeVisible();
    await chooser.locator('summary').focus(); await page.keyboard.press('Enter');
    await expect(chooser).toHaveAttribute('open', '');
    await chooser.locator('select[name="subject_user_id"]').selectOption({ label: fixture.guardianSubjectName });
    await chooser.getByRole('button', { name: 'Ver participação', exact: true }).focus();
    await page.keyboard.press('Enter');
    await expect(page.locator('p.callout').filter({ hasText: 'A responder por' })).toContainText(fixture.guardianSubjectName);
    await expect(page.getByRole('link', { name: 'Voltar aos eventos' })).toBeVisible();
    await axeAndWidth(browser, page, fixture.guardianStorageState, 'dark');
  } finally { await context.close(); }
});
