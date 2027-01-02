'use client';

import Link from 'next/link';
import { useState } from 'react';
import { CheckField, Fields, Note, SelectField, Table, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { corrected } from '@binas/staff-web/correcting';
import { useForm, useFresh, useLoad, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { newId } from '@binas/staff-web/new-id';
import { Form, Loaded } from '@binas/staff-web/parts';
import { usePaysInto } from './fields';
import { AliasState, kinds, Listed, paysInto, placeOfAlias, proofs, type Kind } from './words';

const right = 'aliases.alias.save';
type Input = Schemas['AliasInput'];

/** The short names with which one client is paid. */
export function AliasesOfClient({ id, company, open }: { id: string; company: boolean; open: boolean }) {
  const { makes } = useRights();
  const list = useLoad(`aliases of ${id}`, (signal) => core.GET('/aliases', { params: { query: { client: id, limit: 100 } }, signal }));
  useFresh(list.again);
  return (
    <>
      <p className="soft">People can pay this client with a short name. They do not see the account number.</p>
      <Table label="Aliases" rows={list.data?.items} rowKey={(a) => a.id} problem={list.problem?.text} empty="This client has no alias yet." columns={[
        { name: 'Alias', cell: (a) => <Link href={placeOfAlias(a.id)}>{a.shown}</Link> },
        { name: 'Type', cell: (a) => kinds[a.kind] },
        { name: 'Pays into', cell: (a) => <span className="num">{paysInto(a)}</span> },
        { name: 'National list', cell: (a) => <Listed of={a} /> },
        { name: 'Status', cell: (a) => <AliasState of={a} /> },
      ]} />
      {open && makes(right) && <Give key={list.data?.items.length ?? 0} client={id} company={company} done={list.again} />}
    </>
  );
}

function Give({ client, company, done }: { client: string; company: boolean; done: () => void }) {
  const rules = useLoad('alias rule for a client', (signal) => core.GET('/alias-rule', { signal }));
  return <Loaded from={{ data: rules.data ?? (rules.problem ? null : undefined) }}>{(r) => <Fill client={client} company={company} rule={r ?? undefined} done={done} />}</Loaded>;
}

function Fill({ client, company, rule, done }: { client: string; company: boolean; rule?: Schemas['AliasRule']; done: () => void }) {
  const before = corrected(right);
  const sent = before?.content as Input | undefined;
  const [id] = useState(() => before?.address.match(/\/aliases\/([^/?]+)/)?.[1] ?? newId());
  // Without the right to see the rules, all kinds can be tried and the core says no.
  const possible = (Object.keys(kinds) as Kind[]).filter((k) => (company || k !== 'merchant') && (rule?.kinds.find((r) => r.kind === k)?.allowed ?? true));
  const { f, set } = useForm({ kind: possible[0] ?? 'name', value: '', wide: false }, right);
  const [into, setInto] = useState(sent?.accounts ?? []);
  const saving = useSaving(right);
  const { at } = saving;
  const choose = usePaysInto(client, into, setInto, saving.within('accounts'));
  const wide = rule?.kinds.find((r) => r.kind === f.kind)?.wide ?? true;
  if (!possible.length) return <Note>The rules allow no alias at the moment.</Note>;
  return (
    <Form title="Give an alias" right={right} saving={saving} fields={['kind', 'value', 'wide', 'accounts', 'accounts.']} onSave={async () => {
      const body: Input = { version: 0, client_id: client, kind: f.kind, value: f.kind === 'qr' ? undefined : f.value.trim(), accounts: into, wide: wide && f.wide };
      if (f.kind !== 'qr' && !body.value) return saving.miss('value');
      if (!into.length) return saving.miss('accounts');
      if (await saving.save({ id, ...body }, (header) => core.PUT('/aliases/{id}', { params: { path: { id }, header }, body }))) done();
    }}>
      <Fields>
        <SelectField label="Type" value={f.kind} onChange={(e) => set('kind', e.target.value as Kind)} options={possible.map((k) => ({ value: k, name: kinds[k] }))} problem={at('kind')} hint={`Proof: ${proofs[f.kind].toLowerCase()}`} />
        {f.kind !== 'qr' && <TextField label={kinds[f.kind]} required maxLength={200} autoComplete="off" value={f.value} onChange={(e) => set('value', e.target.value)} problem={at('value')}
          hint={f.kind === 'name' && rule ? `${rule.shortest} to ${rule.longest} letters a to z${rule.dot ? ', digits or points' : ' or digits'}` : f.kind === 'merchant' ? '6 to 12 digits' : undefined} />}
        {choose}
      </Fields>
      {wide && <CheckField label="The client agrees that other banks find it in the national list" checked={f.wide} onChange={(e) => set('wide', e.target.checked)} />}
      {at('wide') && <span className="field-problem" role="alert">{at('wide')}</span>}
      {(f.kind === 'phone' || f.kind === 'email') && <Note>It works after the client proved it with a code. You can send the code when this is approved.</Note>}
    </Form>
  );
}
