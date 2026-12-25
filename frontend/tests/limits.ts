import type { Page } from '@playwright/test';
import { get } from './accounts';
import { put } from './people';
import { test } from './quiet';

type Office = { id: string; name: string; version: number };

/**
 * A branch that no other test limits or blocks, because their clients would be stopped too.
 * Each number has 21 branches of its own at each size, so that a second run finds another one.
 */
export async function ownBranch(page: Page, nth: number) {
  if (nth > 16) throw new Error('there are only 16 numbers');
  const own = 2 * (nth - 1) + (test.info().project.name === 'phone' ? 1 : 0);
  const at = 40 + own * 21 + (Math.floor(Date.now() / 1000) % 21);
  const { items } = await get<{ items: Office[] }>(page, `/offices?search=B-${at}&limit=1`);
  return items[0]!;
}

/** Clients who cannot take out money need a number to call: that of head office. */
export async function helpNumber(page: Page) {
  const { items } = await get<{ items: { id: string; belongs_to?: object }[] }>(page, '/offices?limit=1&search=HO');
  const read = () => get<Record<string, unknown> & { id: string; version: number; name: string; external_id: string; opened_on: string; country_code: string; level: { id: string }; details?: Record<string, unknown> }>(page, `/offices/${items[0]!.id}`);
  const top = await read();
  if (top.details?.phone) return;
  const { name, external_id, opened_on, country_code, version, level, details } = top;
  try {
    await put(page, `/offices/${top.id}`, { version, name, external_id, opened_on, country_code, level_id: level.id, details: { ...details, phone: '+251111000000' } });
  } catch (problem) { // a test beside this one can be faster
    if (!(await read()).details?.phone) throw problem;
  }
}
