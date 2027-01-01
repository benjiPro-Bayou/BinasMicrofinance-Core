import { useSyncExternalStore } from 'react';
import type { Schemas } from '@binas/api-client';

/** A request that was sent back, while its maker corrects it on the page where it was made. It stays for this tab only. The address tells which part of a record it changes, and the place is that page. */
export type Correcting = { id: string; number: number; action: string; reason: string; content: Record<string, unknown>; address: string; place: string; files: Schemas['File'][] };

const key = 'binas-correcting';
const listeners = new Set<() => void>();
let last: { text: string | null; value?: Correcting } = { text: null };

export function correcting(): Correcting | undefined {
  const text = sessionStorage.getItem(key);
  // The same object each time, or React would draw without end.
  if (text !== last.text) last = { text, value: text ? JSON.parse(text) as Correcting : undefined };
  return last.value;
}

export function correct(what?: Correcting) {
  if (what) sessionStorage.setItem(key, JSON.stringify(what));
  else sessionStorage.removeItem(key);
  listeners.forEach((tell) => tell());
}

const listen = (tell: () => void) => { listeners.add(tell); return () => listeners.delete(tell); };
export const useCorrecting = () => useSyncExternalStore(listen, correcting, () => undefined);

/** The request that a form with this right corrects. The page of another record begins with its own values, and so does a form that goes to another address. */
export function corrected(right?: string, address = '') {
  const now = correcting();
  const record = now?.place.match(/[0-9a-f-]{36}/)?.[0];
  return right && now?.action === right && now.address.includes(address) && (!record || location.pathname.includes(record)) ? now : undefined;
}

/** The request that is corrected on this page, whatever it does. */
export const correctedHere = () => corrected(correcting()?.action);

/** Puts what was sent into the fields of the same name. Fields that show a chosen name, such as an office, are chosen again. */
export function withSent<T extends object>(first: T, right?: string, address?: string): T {
  const now = corrected(right, address);
  if (!now) return first;
  const sent = { ...now.content, ...(now.content.details as object | undefined) } as Record<string, unknown>;
  const fits = Object.keys(first).filter((k) => sent[k] !== undefined && sent[k] !== null);
  return { ...first, ...Object.fromEntries(fits.map((k) => [k, sent[k]])) };
}

/** The key behind a word in an address: of the paper in /v1/clients/…/papers/…. */
export const keyAfter = (address: string | undefined, word: string) => address?.match(new RegExp(`/${word}/([^/?]+)`))?.[1];
