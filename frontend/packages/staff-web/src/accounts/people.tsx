'use client';

import { useState } from 'react';
import { Button, CheckField, Fields, FindField, Note, SelectField, Table, TextField, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { roles, signaturesFor, signersOf, signings, type Full } from './words';
import { findClients } from '../clients/find';

export type Person = Choice & { role: Schemas['AccountRole'] };
export type Group = { people: Person[]; signing: Schemas['SigningRule']; all_above: string };

/** Other owners, people who may sign, and how many must sign. */
export function PeopleFields({ value, onChange, owners, signers, within, at }: {
  value: Group; onChange: (value: Group) => void;
  /** So many owners at the most, with the first one. */
  owners: number; signers: boolean; within?: string; at: (field: string) => string | undefined;
}) {
  const may = [...(owners > 1 ? ['owner' as const] : []), ...(signers ? ['signer' as const] : [])];
  const { people } = value;
  if (!may.length && !people.length) return null;
  const set = (more: Partial<Group>) => onChange({ ...value, ...more });
  const change = (id: string, role: Person['role']) => set({ people: people.map((p) => (p.id === id ? { ...p, role } : p)) });
  return (
    <>
      <h3>Other people of the account</h3>
      <Fields>
        <FindField label="Add a person" value={undefined} onChange={(c) => c && !people.some((p) => p.id === c.id) && set({ people: [...people, { ...c, role: may[0] ?? 'signer' }] })} find={findClients('person')} problem={within}
          placeholder="Name, number or phone" hint={owners > 1 ? `Up to ${owners} owners. Each of them must be a client` : 'Who may sign for the owner. Each must be a client'} />
      </Fields>
      {people.length > 0 && <Table label="Other people of the account" rows={people} rowKey={(p) => p.id} columns={[
        { name: 'Name', cell: (p) => p.name }, { name: 'Number and office', cell: (p) => p.note },
        { name: 'Role', cell: (p) => <SelectField hideLabel label={`Role of ${p.name}`} value={p.role} onChange={(e) => change(p.id, e.target.value as Person['role'])} options={(may.includes(p.role) ? may : [p.role, ...may]).map((r) => ({ value: r, name: roles[r] }))} /> },
        { name: '', cell: (p) => <Button aria-label={`Remove ${p.name}`} onClick={() => set({ people: people.filter((o) => o.id !== p.id) })}>Remove</Button> },
      ]} />}
      {people.length > 0 && <Fields>
        <SelectField label="Who signs" value={value.signing} onChange={(e) => set({ signing: e.target.value as Group['signing'] })} problem={at('signing')} options={Object.entries(signings).map(([v, name]) => ({ value: v, name }))} />
        {value.signing !== 'all' && <TextField label="Above this amount all sign" inputMode="decimal" autoComplete="off" value={value.all_above} onChange={(e) => set({ all_above: e.target.value })} problem={at('all_above')} hint="Empty: never" />}
      </Fields>}
    </>
  );
}

/** Who signed the paper of a payment. Nothing is asked when one signature is enough. With `always`, it is asked who came as soon as several may sign. */
export function useSigned(account: Pick<Full, 'account' | 'people' | 'signing' | 'all_above'>, sum = '', { always = false, first = [] as string[] } = {}) {
  const [signed, setSigned] = useState<string[]>(first);
  const can = signersOf(account);
  const need = signaturesFor(account, sum);
  const asked = need > 1 || (always && can.length > 1);
  const field = !asked ? null : (
    <fieldset className="choose">
      <legend>Who signed the paper</legend>
      <Note>{need === can.length ? 'All of them must sign.' : `${need} of ${can.length} must sign.`} Compare the signatures with the ones in the papers of the clients.</Note>
      {can.map((c) => <CheckField key={c.id} label={c.name} checked={signed.includes(c.id)} onChange={(e) => setSigned(e.target.checked ? [...signed, c.id] : signed.filter((id) => id !== c.id))} />)}
    </fieldset>
  );
  return { field, signed_by: asked ? signed : undefined, missing: asked && signed.length < need, need };
}
