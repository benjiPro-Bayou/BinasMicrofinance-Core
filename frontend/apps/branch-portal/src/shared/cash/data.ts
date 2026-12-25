import { useState } from 'react';
import type { Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { correcting } from '@binas/staff-web/correcting';
import { useFresh, useLoad } from '@binas/staff-web/data';
import { useMe } from '@binas/staff-web/me';

export type Money = Schemas['CashMoney'];
export type Notes = Schemas['CashNotes'];
export type Move = Schemas['CashMove'];
export type Counted = Schemas['CashCountInput'];

export function useMyDrawer() {
  const mine = useLoad('my-drawer', (signal) => core.GET('/my-drawer', { signal }));
  useFresh(mine.again);
  return mine;
}

const key = 'binas-cash-office';

/** The office whose cash is shown: the own one, or another one that was chosen. It stays for this tab. */
export function useOffice() {
  const { me } = useMe();
  const [chosen, setChosen] = useState<Choice | undefined>(() => {
    const text = typeof sessionStorage === 'undefined' ? null : sessionStorage.getItem(key);
    return text ? JSON.parse(text) as Choice : undefined;
  });
  return {
    office: chosen ?? (me ? { id: me.office.id, name: me.office.name } : undefined),
    choose: (office?: Choice) => {
      if (office) sessionStorage.setItem(key, JSON.stringify(office));
      else sessionStorage.removeItem(key);
      setChosen(office);
    },
  };
}

export function useDrawers(office?: string) {
  const list = useLoad<Schemas['CashDrawerList']>(`drawers ${office}`, async (signal) => office ? core.GET('/offices/{id}/drawers', { params: { path: { id: office } }, signal }) : {});
  useFresh(list.again);
  return list;
}

/** Who looks after how many clients of an office. */
export function useOfficers(office?: string) {
  const list = useLoad<Schemas['OfficerList']>(`officers ${office}`, async (signal) => office ? core.GET('/officers', { params: { query: { office } }, signal }) : {});
  useFresh(list.again);
  return list;
}

/** The tab that opens first: the one where a request that was sent back is corrected. */
export const tabOf = (actions: string[]) => Math.max(0, actions.indexOf(correcting()?.action ?? ''));

/** Only notes with at least one piece are sent. */
export const pieces = (notes: Notes): Notes => Object.fromEntries(Object.entries(notes).filter(([, n]) => n > 0));
