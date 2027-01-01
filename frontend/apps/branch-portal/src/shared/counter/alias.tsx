'use client';

import { useState } from 'react';
import { Button, Card, Details, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { problemOf, type Problem } from '@binas/staff-web/problems';

export type Found = Schemas['AliasFound'];
export const aliasRight = 'aliases.search.view';

/** Searches who is paid with an alias. It is asked only with the button, because each search counts. */
export function useAlias(currency: string) {
  const [value, setValue] = useState('');
  const [answer, setAnswer] = useState<{ key: string; found?: Found; problem?: Problem }>();
  const [busy, setBusy] = useState(false);
  const typed = value.trim();
  const key = `${currency} ${typed}`;
  const now = answer?.key === key ? answer : undefined;
  async function search() {
    if (typed.length < 3) return setAnswer({ key, problem: { ...problemOf({ code: 'field_missing' }), field: 'value' } });
    setBusy(true);
    let got: { data?: Found; error?: unknown };
    try { got = await core.POST('/alias-search', { body: { value: typed, currency } }); } catch { got = { error: {} }; }
    setBusy(false);
    setAnswer({ key, found: got.data, problem: got.data ? undefined : problemOf(got.error) });
  }
  return { value, setValue, search, busy, found: now?.found, problem: now?.problem?.text };
}

export function AliasField({ of, problem, label = 'Alias' }: { of: ReturnType<typeof useAlias>; problem?: string; label?: string }) {
  return (
    <>
      <TextField label={label} required maxLength={200} autoComplete="off" value={of.value} onChange={(e) => of.setValue(e.target.value)} problem={of.problem ?? problem} hint="Phone number, chosen name or another alias"
        onKeyDown={(e) => { if (e.key === 'Enter' && !of.found) { e.preventDefault(); void of.search(); } }} />
      {!of.found && <div className="row"><Button look="main" disabled={of.busy} onClick={of.search}>{of.busy ? 'Searching' : 'Find who gets it'}</Button></div>}
    </>
  );
}

/** The sender must not learn the account number or the whole name, so the teller does not see them here either. */
export const WhoGetsIt = ({ of }: { of: Found }) => (
  <Card title="Who gets it">
    <p className="figure"><strong>{of.name}</strong></p>
    <Details items={[['Searched for', of.shown], ...(of.payer ? [['Pays for', of.payer] as [string, string]] : []), ['Bank', of.bank?.name ?? 'Here']]} />
    <p className="soft">Read the name to the client before you send it.{of.name.includes('•') && ' A part of it stays hidden.'}</p>
  </Card>
);
