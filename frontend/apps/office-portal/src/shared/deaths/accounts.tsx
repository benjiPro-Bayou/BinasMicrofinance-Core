'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, Card, Chip, Details, Fields, FindField, Note, SelectField, TextField, type Choice } from '@binas/ui-web';
import { accountOf, findAccounts } from '@binas/staff-web/accounts/find';
import { kinds, placeOfAccount, statuses, sum } from '@binas/staff-web/accounts/words';
import { FilesField, type FileFacts } from '@binas/staff-web/clients/files';
import { placeOfClient } from '@binas/staff-web/clients/find';
import { core } from '@binas/staff-web/core';
import { corrected } from '@binas/staff-web/correcting';
import { useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { zero } from '@binas/staff-web/loans/parts';
import { useRights } from '@binas/staff-web/me';
import { Form, fullDay, Loaded } from '@binas/staff-web/parts';
import type { Full, Known } from './words';

type OfAccount = Known & { x: Full['accounts'][number] };
const right = 'deaths.family.pay';

export const Accounts = ({ d, may, done }: Known & { may: boolean }) => <>{d.accounts.map((x) => <OneAccount key={x.account.id} d={d} x={x} may={may} done={done} />)}</>;

function OneAccount({ d, x, may, done }: OfAccount & { may: boolean }) {
  const { makes } = useRights();
  const { account: a, owners } = x;
  const [open, setOpen] = useState(() => !!corrected(right, `/accounts/${a.id}/`));
  const joint = owners.length > 0;
  return (
    <Card title={`${kinds[a.kind][0]} ${a.number}`} right={<Chip tone={statuses[a.status][1]}>{statuses[a.status][0]}</Chip>}>
      <Details items={[
        ['On it', sum(a.currency, a.balance)], ['Account', <Link key="account" href={placeOfAccount(a)}>{a.product.name}, <span className="num">{a.number}</span></Link>],
        ...(joint ? [['Also owned by', owners.map((o, n) => <span key={o.id}>{n > 0 && ', '}<Link href={placeOfClient({ kind: 'person', id: o.id })}>{o.name}</Link></span>)] as [string, React.ReactNode]] : []),
      ]} />
      {!zero(x.out) && <Note tone="bad">{sum(a.currency, x.out)} went out since {fullDay(d.death.died_on)}, before anybody told us. Look at the account and ask the family.</Note>}
      {may && makes(right) && (open ? (joint ? <GoesOn d={d} x={x} done={done} onCancel={() => setOpen(false)} /> : <ToFamily d={d} x={x} done={done} onCancel={() => setOpen(false)} />)
        : <div className="row"><Button onClick={() => setOpen(true)}>{joint ? 'Go on with another owner' : 'Give it to the family'}</Button></div>)}
    </Card>
  );
}

type Open = OfAccount & { onCancel: () => void };

function ToFamily(of: Open) {
  const [sent] = useState(() => corrected(right, `/accounts/${of.x.account.id}/`)?.content.to_id as string | undefined);
  const first = useLoad<Choice | null>(`account ${sent}`, async () => ({ data: (await accountOf(sent)) ?? null }));
  return <Loaded from={first}>{(to) => <Give {...of} first={to ?? undefined} />}</Loaded>;
}

function Give({ d, x, done, onCancel, first }: Open & { first?: Choice }) {
  const { account: a } = x;
  const path = { id: d.death.id, account: a.id }, address = `/accounts/${a.id}/`;
  const [to, setTo] = useState(first);
  const { f, set } = useForm({ note: '' }, right, address);
  const [files, setFiles] = useState<FileFacts[]>(() => corrected(right, address)?.files ?? []);
  const saving = useSaving(right, address);
  return (
    <Form title="Give it to the family" right={right} saving={saving} fields={['to_id', 'note', 'files']} onCancel={onCancel} onSave={async () => {
      if (!to) return saving.miss('to_id');
      if (!files.length) return saving.miss('files');
      const body = { version: d.version, to_id: to.id, note: f.note.trim() || undefined, files: files.map((y) => y.id) };
      if (await saving.save({ path, ...body }, (header) => core.POST('/deaths/{id}/accounts/{account}/family', { params: { path, header }, body }))) done();
    }}>
      <Note>All the money with its interest until today goes to an account of somebody who inherits, and this account is closed. It costs nothing. This cannot be taken back. Every loan needs somebody who pays it first.</Note>
      <Fields>
        <FindField label="Savings account of the family" required value={to} onChange={setTo} find={findAccounts({ kind: 'savings', currency: a.currency, not: a.id })} problem={saving.at('to_id')} placeholder="Number or name" hint="Whoever inherits becomes a client first. A new account can begin with this money" />
        <FilesField label="Paper that says who inherits" required value={files} onChange={setFiles} problem={saving.at('files') ?? saving.within('files')} />
        <TextField label="Note" wide maxLength={300} value={f.note} onChange={(e) => set('note', e.target.value)} problem={saving.at('note')} />
      </Fields>
    </Form>
  );
}

function GoesOn({ d, x, done, onCancel }: Open) {
  const { account: a, owners } = x;
  const path = { id: d.death.id, account: a.id }, address = `/accounts/${a.id}/`;
  const { f, set } = useForm({ client_id: owners[0]!.id, note: '' }, right, address);
  const [files, setFiles] = useState<FileFacts[]>(() => corrected(right, address)?.files ?? []);
  const saving = useSaving(right, address);
  return (
    <Form title="Go on with another owner" right={right} saving={saving} fields={['client_id', 'note', 'files']} onCancel={onCancel} onSave={async () => {
      if (!files.length) return saving.miss('files');
      const body = { version: d.version, client_id: f.client_id, note: f.note.trim() || undefined, files: files.map((y) => y.id) };
      if (await saving.save({ path, ...body }, (header) => core.POST('/deaths/{id}/accounts/{account}/owner', { params: { path, header }, body }))) done();
    }}>
      <Note>The account keeps its number and its money. The client who died does not own it any more.</Note>
      <Fields>
        <SelectField label="First owner from now on" required value={f.client_id} onChange={(e) => set('client_id', e.target.value)} options={owners.map((o) => ({ value: o.id, name: o.name }))} problem={saving.at('client_id')} />
        <FilesField label="What the owners and the family agreed" required value={files} onChange={setFiles} problem={saving.at('files') ?? saving.within('files')} />
        <TextField label="Note" wide maxLength={300} value={f.note} onChange={(e) => set('note', e.target.value)} problem={saving.at('note')} />
      </Fields>
    </Form>
  );
}
