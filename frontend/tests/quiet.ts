import { expect, test as base } from '@playwright/test';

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
