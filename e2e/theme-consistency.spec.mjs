import { test, expect } from '@playwright/test';
import fs from 'node:fs';

// Read-only, opt-in: reuse the isolated normal fixture, never open preview gates.
const fixturePath = process.env.E2E_UI_REFERENCE_FIXTURE;
test.skip(!fixturePath, 'Needs existing coach/member storage states.');
const fixture = fixturePath ? JSON.parse(fs.readFileSync(fixturePath, 'utf8')) : null;
test.use({ trace: 'off', screenshot: 'off', video: 'off' });

const expected = {
  light: { page: '#f6f8f8', bg: 'rgb(246, 248, 248)', scheme: 'light', chrome: 'rgb(238, 243, 243)' },
  dark: { page: '#12252a', bg: 'rgb(18, 37, 42)', scheme: 'dark', chrome: 'rgb(27, 50, 55)' },
};
async function check(page, theme, testInfo, label) {
  const actual = await page.evaluate(() => {
    const body = getComputedStyle(document.body);
    const header = document.querySelector('.app-rail, .mobile-app-header, .auth-header, .public-header');
    return {
      page: body.getPropertyValue('--c-page').trim(), bg: body.backgroundColor,
      scheme: body.colorScheme, chrome: getComputedStyle(header).backgroundColor,
      overflow: document.documentElement.scrollWidth > innerWidth,
    };
  });
  expect(actual, `${label}: ${page.url()}`).toMatchObject(expected[theme]);
  expect(actual.overflow, `${label}: 320px overflow on ${page.url()}`).toBe(false);
  await page.screenshot({ path: testInfo.outputPath(`${label}-${theme}.png`), fullPage: true });
}

for (const theme of ['light', 'dark']) for (const width of [1280, 320]) {
  test(`coach same-actor Hoje → Planeamento and profile, ${theme}/${width}`, async ({ browser }, testInfo) => {
    const context = await browser.newContext({ storageState: fixture.coachStorageState, colorScheme: theme, viewport: { width, height: 900 }, javaScriptEnabled: false });
    try {
      const page = await context.newPage();
      expect((await page.goto('/today')).status()).toBe(200);
      await check(page, theme, testInfo, 'coach-today');
      await page.getByRole('link', { name: 'Planeamento', exact: true }).click();
      expect(new URL(page.url()).pathname).not.toBe('/today');
      await check(page, theme, testInfo, 'coach-planning');
      await page.goto('/perfil');
      await check(page, theme, testInfo, 'coach-profile');
      await page.goBack();
      await check(page, theme, testInfo, 'coach-back');
      // GET-only; no planning, publication or attendance mutation.
    } finally { await context.close(); }
  });
}
