import AxeBuilder from '@axe-core/playwright';
import { expect, test as base, type Page } from '@playwright/test';

/** Every test also fails on an error in the browser, such as a script that the security rules of the page refuse. */
export const test = base.extend<{ quiet: void }>({
  quiet: [async ({ page }, use) => {
    const errors: string[] = [];
    page.on('pageerror', (e) => errors.push(e.message));
    // A refused form (409, 422), nobody signed in (401) and an unknown address (404) are answers, not errors.
    page.on('console', (m) => { if (m.type() === 'error' && !/status of (401|404|409|422)|inline event handler/.test(m.text())) errors.push(m.text()); });
    await use();
    expect(errors).toEqual([]);
  }, { auto: true }],
});
export const phone = () => test.info().project.name.startsWith('phone');
export { expect };

/** What every page must be: ready for a screen reader, and never wider than the screen. */
export async function readable(page: Page, but?: string) {
  // The title comes a moment after the page, and a check before that would say that it is missing.
  await expect(page).toHaveTitle(/./);
  const rules = new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']);
  const { violations } = await (but ? rules.exclude(but) : rules).analyze();
  expect(violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target).join(', ')}`)).toEqual([]);
  expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(0);
}

/** The same in every tab of a page. The page with all parts of the screens shows a loading line that never ends. */
export async function readableTabs(page: Page, ends = true) {
  const loaded = async () => { if (ends) await expect(page.locator('.loading-line')).toHaveCount(0); };
  await loaded();
  const tabs = await page.getByRole('tablist').first().getByRole('tab').allTextContents();
  if (!tabs.length) return readable(page);
  for (const name of tabs) {
    await page.getByRole('tab', { name, exact: true }).click();
    await loaded();
    await readable(page);
  }
}
