import { useSyncExternalStore } from 'react';

/** A request that was sent back, while its maker corrects it on the page where it was made. It stays for this tab only. */
export type Correcting = { id: string; number: number; action: string; reason: string; content: Record<string, unknown> };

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

/** Puts what was sent into the fields of the same name. Fields that show a chosen name, such as an office, are chosen again. */
export function withSent<T extends object>(first: T, right?: string): T {
  const now = correcting();
  if (!right || now?.action !== right) return first;
  const sent = { ...now.content, ...(now.content.details as object | undefined) } as Record<string, unknown>;
  const fits = Object.keys(first).filter((k) => sent[k] !== undefined && sent[k] !== null);
  return { ...first, ...Object.fromEntries(fits.map((k) => [k, sent[k]])) };
}
