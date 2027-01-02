import type { Browser, Page } from '@playwright/test';
import { get } from '../../../tests/accounts';
import { picture } from '../../../tests/clients';
import { approve, change, password, put } from '../../../tests/people';
import { expect, readable as isReadable, test } from '../../../tests/quiet';

const PIN = '738204';
const officer = 'officer.field';
type Row = { id: string; version: number; [key: string]: unknown };

/** The phone of an officer: a browser with nothing in it, at the door for the field. */
async function phone(browser: Browser) {
  const context = await browser.newContext({ baseURL: 'http://127.0.0.1:3107', viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true, storageState: undefined, reducedMotion: 'reduce' });
  const app = await context.newPage();
  app.setDefaultTimeout(15_000);
  await app.goto('/');
  return app;
}
// Pages behind the one on top are still there, so the last one counts.
const button = (app: Page, name: string | RegExp) => app.getByRole('button', { name, exact: typeof name === 'string' }).filter({ visible: true }).last();
const tap = (app: Page, name: string | RegExp) => button(app, name).click();
const field = (app: Page, label: string) => app.getByRole('textbox', { name: label, exact: true }).filter({ visible: true }).last();
const sees = (app: Page, text: string | RegExp) => expect(app.getByText(text, { exact: typeof text === 'string' }).filter({ visible: true }).last()).toBeVisible({ timeout: 20_000 });
// A page that still comes in is half clear, and its colors say nothing.
const readable = async (app: Page) => { await app.waitForTimeout(500); await isReadable(app); };
const pin = async (app: Page, digits: string) => { for (const d of digits) await tap(app, d); };
const back = (app: Page) => tap(app, 'Back');
const main = (app: Page, name: string) => app.getByRole('tab', { name, exact: true }).filter({ visible: true }).last().click();
async function choose(app: Page, label: string, option: string | RegExp) {
  await tap(app, new RegExp(`^${label}`));
  await app.getByRole('dialog').getByRole('button', { name: option }).filter({ visible: true }).first().click();
}
async function signIn(app: Page) {
  await field(app, 'User name').fill(officer);
  await app.getByLabel('Password', { exact: true }).fill(password);
  await tap(app, 'Sign in');
  const shown = app.getByText(/This is a test copy\. The code is \d{6}\./);
  await field(app, 'Code').fill((await shown.innerText()).match(/\d{6}/)![0]);
  await tap(app, 'Continue');
}
const choosesPin = async (app: Page) => { await sees(app, 'Choose a PIN'); await pin(app, PIN); await sees(app, 'The same PIN again'); await pin(app, PIN); await sees(app, 'Clients who pay today'); };
const office = 'http://127.0.0.1:3101';
/** The office compares the number and lets the newest phone in. */
async function letIn(page: Page) {
  const { items } = await get<{ items: Row[] }>(page, '/field-phones?state=waiting');
  const number = items[0]!.number as number;
  await page.goto(`${office}/office/administration/field-phones`);
  await page.getByRole('button', { name: `Let in F${number}` }).click();
  await isReadable(page);
  await page.getByRole('button', { name: 'Let it in' }).click();
  await expect(page.getByRole('row', { name: new RegExp(`F${number}\\b`) })).toContainText('In use');
  return number;
}
async function opens(app: Page, name: string) {
  await main(app, 'Clients');
  await field(app, 'Name, number or phone').fill(name);
  await tap(app, new RegExp(`\\b${name} `));
}
async function takes(app: Page, name: string, amount: string) {
  await opens(app, name);
  await tap(app, 'Take money');
  await field(app, 'Amount, ETB').fill(amount);
  await tap(app, 'Continue');
  await tap(app, `I have ETB ${amount}`);
}

test('an officer works a day without a connection, and the office gets everything once', async ({ page, browser }) => {
  test.setTimeout(300_000);
  const app = await phone(browser);
  const context = app.context();
  let number = 0;
  const cash = async () => { const all = await get<{ items: { user: { name: string }; holds: string }[] }>(page, '/field-cash'); return Number(all.items.find((c) => c.user.name.includes('field'))?.holds ?? 0); };
  const before = await cash();

  await test.step('the phone is let in, and a PIN opens it', async () => {
    await sees(app, 'Choose your language');
    await readable(app);
    await tap(app, 'Continue');
    await signIn(app);
    await sees(app, 'The office looks at this phone');
    await readable(app);
    await tap(app, 'Look again');
    await sees(app, 'The office has not let this phone in yet.');
    number = await letIn(page);
    await tap(app, 'Look again');
    await sees(app, 'Choose a PIN');
    await pin(app, '121212');
    await sees(app, 'This PIN is too easy to guess. Choose another one.');
    await choosesPin(app);
    await readable(app);
  });
  const mine = await get<{ items: Row[] }>(page, '/clients?search=Meaza&limit=5');
  const meaza = mine.items[0]!;

  await test.step('the whole day is on the phone', async () => {
    await expect(app.getByText(/^Your day comes to the phone/).filter({ visible: true })).toHaveCount(0, { timeout: 90_000 });
    await sees(app, 'Connected');
    await context.setOffline(true);
    await sees(app, 'Abay traders');
    await main(app, 'Collect');
    await sees(app, /^Meaza /);
    await readable(app);
    await opens(app, 'Meaza');
    await sees(app, /^Daily market loan /);
    await readable(app);
    await back(app);
  });

  await test.step('collections, a visit, a note and a new client are written without a connection', async () => {
    await takes(app, 'Meaza', '250');
    await sees(app, /^F\d+-1$/);
    await readable(app);
    await tap(app, 'Done');
    await tap(app, 'Withdrawal');
    await sees(app, 'A withdrawal needs a connection. Without one nobody can see whether the money is there. Nothing was paid out.');
    await tap(app, 'Back');
    await tap(app, 'Plan a visit');
    await field(app, 'Purpose').fill('Look at the shop');
    await tap(app, 'Save');
    await tap(app, 'Write a note');
    await app.getByLabel(/^Note about/).fill('Wants to extend the shop');
    await tap(app, 'Save');
    await back(app);
    await takes(app, 'Tigist', '100');
    await sees(app, /^F\d+-2$/);
    await tap(app, 'Done');
    await back(app);
    await main(app, 'Collect');
    await sees(app, 'ETB 350');
  });
  const first = `Liya${'abcdefghij'[Date.now() % 10]}${'klmnopqrst'[Math.floor(Date.now() / 10) % 10]}`;
  const shot = await picture(page, 'photo.png');
  const shoots = async (what: string) => { const chooser = app.waitForEvent('filechooser'); await tap(app, new RegExp(`^${what}`)); await (await chooser).setFiles(shot); await expect(button(app, new RegExp(`^${what}.*taken`))).toBeVisible(); };
  const signs = async () => { const box = (await app.getByTestId('signature').filter({ visible: true }).last().boundingBox())!; await app.mouse.move(box.x + 30, box.y + 80); await app.mouse.down(); await app.mouse.move(box.x + 120, box.y + 40, { steps: 5 }); await app.mouse.move(box.x + 220, box.y + 100, { steps: 5 }); await app.mouse.up(); };
  await test.step('a new client with photos and a signature, and a loan that waits for the client', async () => {
    await main(app, 'Clients');
    await tap(app, 'New client');
    await field(app, 'First name').fill(first);
    await field(app, 'Last name').fill('Bekele');
    await field(app, 'Born on').fill('19910304');
    await choose(app, 'Gender', 'Female');
    await field(app, 'Mobile number').fill(`09${String(Date.now()).slice(-8)}`);
    await readable(app);
    await tap(app, 'Continue');
    await field(app, 'Town or village').fill('Bole');
    await readable(app);
    await tap(app, 'Continue');
    await choose(app, 'Kind of ID', /Fayda|National ID|Kebele|Passport/);
    await field(app, 'Number of the ID').fill(`ID${Date.now()}`);
    await shoots('Photo of the client');
    await shoots('Photo of the ID');
    await app.getByTestId('signature').scrollIntoViewIfNeeded();
    await signs();
    await readable(app);
    await tap(app, 'Save');
    await sees(app, 'It is safe on this phone and goes to the office with the next connection.');
    await tap(app, /^Ask for a loan/);
    await choose(app, 'Loan product', /Daily market loan/);
    await field(app, 'Amount, ETB').fill('10000');
    await choose(app, 'What the money is for', /Buy stock/);
    await app.getByTestId('signature').filter({ visible: true }).last().scrollIntoViewIfNeeded();
    await signs();
    await app.getByRole('checkbox', { name: /^The client knows/ }).click();
    await readable(app);
    await tap(app, 'Save the application');
    await sees(app, 'This waits until the office said yes to the client.');
  });

  await test.step('the PIN opens what was written, also without a connection', async () => {
    await app.reload().catch(() => {});
    await context.setOffline(false);
    await app.goto('/');
    await context.setOffline(true);
    await sees(app, 'Enter your PIN');
    await readable(app);
    await pin(app, '111112');
    await sees(app, 'This PIN is wrong. Tries left: 4.');
    await pin(app, PIN);
    await sees(app, /^6 entries wait to be sent$/);
    await main(app, 'Today');
    await tap(app, 'Checks');
    await sees(app, /^No connection\. This is how it was /);
    await back(app);
  });

  await test.step('the connection breaks again and again, and every entry arrives once', async () => {
    let n = 0;
    await app.route('**/field/v1/**', async (route) => {
      n++;
      if (n % 4 === 1) return route.abort();
      if (n % 4 === 3) { await route.fetch().catch(() => {}); return route.abort(); }
      return route.continue();
    });
    await context.setOffline(false);
    await tap(app, /entries wait to be sent$/);
    for (let i = 0; i < 40 && !(await app.getByText('This waits').count()) && await app.getByText('On this phone', { exact: true }).filter({ visible: true }).count() > 2; i++) { await tap(app, /^(Send and bring my day|Sending)$/).catch(() => {}); await app.waitForTimeout(400); }
    await app.unroute('**/field/v1/**');
    await expect(async () => { await tap(app, 'Send and bring my day'); await expect(app.getByText('1', { exact: true }).filter({ visible: true }).first()).toBeVisible({ timeout: 3000 }); }).toPass({ timeout: 60_000 });
    const { items } = await get<{ items: { receipt: string; amount: string; state: string }[] }>(page, '/field-collections?limit=100');
    expect(items.filter((c) => c.receipt.startsWith(`F${number}-`)).map((c) => `${c.receipt} ${c.amount}`).sort()).toEqual([`F${number}-1 250.00`, `F${number}-2 100.00`]);
    expect(await cash()).toBe(before + 350);
    // A second person looks at the note and the client, each of them once.
    const asked = (await get<{ items: { id: string; action: string; maker: string }[] }>(page, '/requests?list=to_check&limit=100')).items.filter((r) => r.maker.includes('field'));
    expect(asked.map((r) => r.action).sort()).toEqual(['clients.client.register', 'clients.note.add']);
    for (const r of asked) await approve(r.id);
    // Now the client is there, and the loan that waited for the client goes.
    await expect(async () => {
      await tap(app, 'Send and bring my day');
      await expect(app.getByRole('button', { name: new RegExp(`${first} .*Daily market loan.*Somebody checks it`) }).filter({ visible: true })).toBeVisible({ timeout: 3000 });
      await expect(app.getByRole('button', { name: new RegExp(`${first} .*New client.*Sent`) }).filter({ visible: true })).toBeVisible({ timeout: 1000 });
    }).toPass({ timeout: 60_000 });
    const loans = (await get<{ items: { id: string; action: string; name?: string }[] }>(page, '/requests?list=to_check&limit=100')).items.filter((r) => r.action === 'loans.application.save' && r.name?.startsWith(first));
    expect(loans).toHaveLength(1);
    await approve(loans[0]!.id);
  });

  await test.step('what two people changed at the same client is not lost', async () => {
    const full = () => get<{ version: number; email?: string; details: { version: number; person: { marital_status?: string }; addresses?: { city?: string }[] } }>(page, `/clients/${meaza.id}`);
    await app.goto('/');
    await pin(app, PIN);
    await sees(app, 'Connected');
    await opens(app, 'Meaza');
    await tap(app, 'Change phone, address or work');
    const town = `Town ${Date.now()}`;
    await field(app, 'Email').fill('from.the@phone.example.com');
    await field(app, 'Town or village').fill(town);
    await context.setOffline(true);
    await tap(app, 'Save');
    const before = (await full()).details;
    await put(page, `/clients/${meaza.id}`, { ...before, email: 'from.the.office@example.com', person: { ...before.person, marital_status: 'Widowed' } });
    await context.setOffline(false);
    await expect(app.getByText('Changed twice').filter({ visible: true }).last()).toBeVisible({ timeout: 50_000 }); // the app tries again every 20 seconds
    await tap(app, /Change a client/);
    await sees(app, 'Somebody else changed the same thing in the meantime. What only you changed is kept. Choose what is right here.');
    await readable(app);
    await choose(app, 'Email', 'from.the@phone.example.com');
    await tap(app, 'Save');
    await expect(async () => {
      const asked = (await get<{ items: { id: string; action: string; maker: string }[] }>(page, '/requests?list=to_check&limit=100')).items.filter((r) => r.maker.includes('field') && r.action === 'clients.client.save');
      expect(asked).toHaveLength(1);
      await approve(asked[0]!.id);
    }).toPass({ timeout: 30_000 });
    const { email, details: d } = await full();
    expect([email, d.person.marital_status, d.addresses?.[0]?.city]).toEqual(['f•••@phone.example.com', 'Widowed', town]);
  });

  await test.step('the office corrects an entry, and a second person looks at it', async () => {
    await page.goto(`${office}/office/back-office/field-work`);
    await expect(page.getByRole('row', { name: /officer field/ })).toBeVisible();
    await isReadable(page);
    await page.getByRole('button', { name: 'What officer field took' }).click();
    await page.getByRole('button', { name: `Correct F${number}-2` }).click();
    const form = page.locator('form');
    await expect(form.getByLabel(/^For/)).toContainText('Daily market loan');
    await form.getByLabel('Amount, ETB').fill('60');
    await form.getByLabel('Reason').fill('The client gave 60, the phone says 100');
    await isReadable(page);
    await change(page);
    await expect(async () => expect(await cash()).toBe(before + 310)).toPass({ timeout: 10_000 });
    await page.getByRole('tab', { name: 'Visits' }).click();
    await isReadable(page);
  });

  await test.step('five wrong PINs need the password again, and a blocked phone is empty', async () => {
    await back(app);
    await context.setOffline(true);
    await takes(app, 'Tigist', '50');
    await sees(app, /^F\d+-3$/);
    await context.setOffline(false);
    await app.route('**/field/v1/**', (route) => route.abort());
    await app.goto('/');
    for (const left of [4, 3, 2, 1]) { await pin(app, '111112'); await sees(app, `This PIN is wrong. Tries left: ${left}.`); }
    await pin(app, '111112');
    await sees(app, 'For safety, sign in with your password and a code again. What you wrote is still here.');
    await app.goto('/');
    await sees(app, 'Sign in');
    await app.unroute('**/field/v1/**');
    await signIn(app);
    await choosesPin(app);
    await expect(async () => expect(await cash()).toBe(before + 360)).toPass({ timeout: 30_000 });
    await page.goto(`${office}/office/administration/field-phones`);
    await page.getByRole('button', { name: `Block F${number}` }).click();
    await page.getByLabel('Reason').fill('The phone was lost');
    await isReadable(page);
    await page.getByRole('button', { name: 'Block it' }).click();
    await expect(page.getByRole('row', { name: new RegExp(`F${number}\\b`) })).toContainText('Blocked');
    await main(app, 'Collect');
    await sees(app, 'This phone was blocked by the office. The data on it was erased.');
    expect(await app.evaluate(() => new Promise((done) => { const ask = indexedDB.open('binas.field', 1); ask.onsuccess = () => { const all = ask.result.transaction('kept').objectStore('kept').count(); all.onsuccess = () => done(all.result); }; }))).toBe(0);
    await signIn(app);
    await sees(app, /blocked/);
  });
});
