'use client';

import { Chip, Note, Table } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { useLoad } from '@binas/staff-web/data';
import { fullDay, fullTime } from '@binas/staff-web/parts';
import { useFresh } from './data';

type Vault = Schemas['CashVault'];

export function useVault(office?: string) {
  const vault = useLoad<Vault>(`vault ${office}`, async (signal) => office ? core.GET('/offices/{id}/vault', { params: { path: { id: office } }, signal }) : {});
  useFresh(vault.again);
  return vault;
}

/** What lies in the vault and with the tellers, in each currency. */
export function VaultNow({ vault: v }: { vault: Vault }) {
  const apart = v.cash.filter((c) => c.amount !== c.books);
  return (
    <>
      {v.day_closed ? <Note tone="good">The day {fullDay(v.date)} is closed{v.closed_by && ` by ${v.closed_by}`}. Cash moves again on the next business day.</Note>
        : <p>{fullDay(v.date)}, {v.open_drawers === 0 ? 'no drawer is open' : v.open_drawers === 1 ? '1 drawer is open' : `${v.open_drawers} drawers are open`}.</p>}
      {apart.length > 0 && <Note tone="wait">The books do not say the same as the vault in {apart.map((c) => c.currency).join(', ')}. Somebody booked by hand on the account of the vault. Ask an accountant.</Note>}
      <Table label="Cash of the office" rows={v.cash} rowKey={(c) => c.currency} empty="No currency is in use." columns={[
        { name: 'Currency', cell: (c) => c.currency },
        { name: 'In the vault', right: true, cell: (c) => <strong>{amount(c.amount)}</strong> },
        { name: 'On its way to tellers', right: true, cell: (c) => amount(c.held) },
        { name: 'With tellers', right: true, cell: (c) => amount(c.with_drawers) },
        { name: 'In the books', right: true, cell: (c) => <>{amount(c.books)}{c.books !== c.amount && <> <Chip tone="wait">Not the same</Chip></>}</> },
        { name: 'Last count', cell: (c) => c.counted_at ? `${fullTime(c.counted_at)}, ${c.counted_by}` : 'Never' },
      ]} />
    </>
  );
}
