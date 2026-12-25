import { newRequestNumber } from '@binas/api-client';
import type { Page } from '@playwright/test';
import { get } from './accounts';
import { put } from './people';

type Drawer = { turn?: { id: string; cash: { currency: string; amount: string }[] }; currencies: { code: string; notes: string[] }[]; moves: { id: string; to_me: boolean }[] };

/** Opens a drawer with cash of the vault, as the supervisor and the teller do it on their pages. */
export async function openDrawer(page: Page, office: { id: string }, notes: number) {
  await closeDrawer(page);
  const drawer = newRequestNumber();
  const { id: user_id } = await get<{ id: string }>(page, '/me');
  await put(page, `/drawers/${drawer}`, { version: 0, office_id: office.id, name: `Counter ${Date.now() % 1_000_000}`, most: [], status: 'active' });
  await put(page, `/drawers/${drawer}/cashiers/${newRequestNumber()}`, { version: 0, user_id, starts_on: '2026-12-01', ends_on: '2027-12-31' });
  const { items } = await get<{ items: { id: string; code: string }[] }>(page, '/ledger/accounts?search=10200&limit=5');
  await put(page, `/offices/${office.id}/vault/bank`, { direction: 'from_bank', account_id: items.find((a) => a.code === '10200')!.id, currency: 'ETB', notes: { 200: notes }, slip: 'S-1' }, 'POST');
  await put(page, '/my-drawer/open', { drawer_id: drawer, cash: [{ currency: 'ETB', amount: `${notes * 200}` }] }, 'POST');
  const { moves } = await get<Drawer>(page, '/my-drawer');
  await page.request.post(`/v1/cash-moves/${moves.find((m) => m.to_me)!.id}/accept`, { data: { notes: { 200: notes } }, headers: { 'Request-Number': newRequestNumber(), Origin: 'http://127.0.0.1:3101' } });
}

/** Counts what should be there and closes. One person has one open drawer at a time, so the next test needs this. */
export async function closeDrawer(page: Page) {
  const { turn, currencies } = await get<Drawer>(page, '/my-drawer');
  if (!turn) return;
  await put(page, '/my-drawer/close', { turn_id: turn.id, counts: turn.cash.map(({ currency, amount }) => {
    let left = Math.round(Number(amount) * 100);
    const notes: Record<string, number> = {};
    for (const n of [...currencies.find((c) => c.code === currency)!.notes].sort((a, b) => Number(b) - Number(a))) {
      const worth = Math.round(Number(n) * 100);
      if (left >= worth) { notes[n] = Math.floor(left / worth); left %= worth; }
    }
    return { currency, expected: amount, notes };
  }) }, 'POST');
}

/** An ID paper, a photo and a signature, so that the client may have more money and the teller can compare them. */
export async function addPapers(page: Page, client: string) {
  const picture = await page.screenshot({ clip: { x: 0, y: 0, width: 160, height: 200 } });
  for (const [kind, more] of Object.entries({ identity: { type: 'Kebele ID', number: `K-${newRequestNumber().slice(-12)}`, issued_on: '2024-01-01' }, photo: {}, signature: {} })) {
    const file = await page.request.post(`/v1/files?name=${kind}.png`, { data: picture, headers: { 'Content-Type': 'application/octet-stream', 'Request-Number': newRequestNumber(), Origin: 'http://127.0.0.1:3101' } });
    await put(page, `/clients/${client}/papers/${newRequestNumber()}`, { version: 0, kind, files: [(await file.json() as { id: string }).id], status: 'active', ...more });
  }
}
