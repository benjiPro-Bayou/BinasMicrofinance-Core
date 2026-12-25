'use client';

import { useState } from 'react';
import { Button, Card, Chip, Details, Fields, Note, SelectField, TextArea, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount, typed } from '@binas/staff-web/amounts';
import { FilesField, type FileFacts } from '@binas/staff-web/clients/files';
import { core } from '@binas/staff-web/core';
import { corrected } from '@binas/staff-web/correcting';
import { useCalm, useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { Form, fullDay } from '@binas/staff-web/parts';
import { courts, options, securities, type Known } from './words';

type Security = Schemas['LateSecurity'];

export const Court = (known: Known) => (known.a.late.waits ? <Case a={known.a} /> : <SaveCourt {...known} />);

/** The case while something else waits for a second person. */
const Case = ({ a: { court: c, late } }: { a: Known['a'] }) => c && (
  <Card title="Case in court" right={<Chip tone={courts[c.state][1]}>{courts[c.state][0]}</Chip>}>
    <Details items={[['Court', c.court], ['Number of the case', c.number], ...(c.next_on ? [['Next day in court', fullDay(c.next_on)] as [string, string]] : []), ['Costs until now', `${late.loan.currency} ${amount(c.costs)}`]]} />
  </Card>
);

function SaveCourt({ a, done }: Known) {
  const right = 'recovery.court.save';
  const { id, currency } = a.late.loan;
  const c = a.court;
  const { f, set } = useForm({ court: c?.court ?? '', number: c?.number ?? '', state: c?.state ?? 'open' as keyof typeof courts, next_on: c?.next_on ?? '', costs: c?.costs ?? '0', note: '' }, right);
  const [files, setFiles] = useState<FileFacts[]>(() => corrected(right)?.files ?? []);
  const saving = useSaving(right);
  return (
    <Form title="Case in court" right={right} saving={saving} fields={['court', 'number', 'state', 'next_on', 'costs', 'note', 'files']} onSave={async () => {
      const body = { version: c?.version ?? 0, court: f.court.trim(), number: f.number.trim(), state: f.state, next_on: (f.state === 'open' && f.next_on) || undefined, costs: typed(f.costs), note: f.note.trim() || undefined, files: files.map((x) => x.id) };
      if (await saving.save({ id, ...body }, (header) => core.PUT('/late-loans/{id}/court', { params: { path: { id }, header }, body }))) done();
    }}>
      <Fields>
        <TextField label="Court" required maxLength={200} value={f.court} onChange={(e) => set('court', e.target.value)} problem={saving.at('court')} />
        <TextField label="Number of the case" required maxLength={60} value={f.number} onChange={(e) => set('number', e.target.value)} problem={saving.at('number')} />
        <SelectField label="State" value={f.state} onChange={(e) => set('state', e.target.value as typeof f.state)} options={options(courts)} problem={saving.at('state')} />
        {f.state === 'open' && <TextField label="Next day in court" type="date" value={f.next_on} onChange={(e) => set('next_on', e.target.value)} problem={saving.at('next_on')} />}
        <TextField label="Costs until now" required inputMode="decimal" autoComplete="off" value={f.costs} onChange={(e) => set('costs', e.target.value)} problem={saving.at('costs')} hint={`${currency}. For information: it is not booked here`} />
      </Fields>
      <TextArea label="What happened" maxLength={1000} value={f.note} onChange={(e) => set('note', e.target.value)} problem={saving.at('note')} />
      <Fields><FilesField label="Papers" value={files} onChange={setFiles} problem={saving.at('files')} /></Fields>
    </Form>
  );
}

export const Securities = ({ a, done }: Known) => <div className="stack">{a.securities.map((s) => <One key={`${s.item} ${s.version}`} a={a} done={done} s={s} />)}</div>;

type Way = 'take' | 'return' | 'sell';
function One({ a, done, s }: Known & { s: Security }) {
  const { makes } = useRights();
  const { currency } = a.late.loan;
  const at = `/securities/${s.item}/`;
  const [way, setWay] = useState<Way | undefined>(() => (corrected('recovery.security.sell', at) ? 'sell' : corrected('recovery.security.take', `${at}return`) ? 'return' : corrected('recovery.security.take', `${at}taking`) ? 'take' : undefined));
  const [name, tone] = securities[s.state];
  const free = s.state === 'here' || s.state === 'returned';
  const known = { a, done, s, close: () => setWay(undefined) };
  const act = a.late.waits ? undefined : way;
  return (
    <>
      <Card title={s.name} right={<Chip tone={tone}>{name}</Chip>}>
        <Details items={[
          ['Owner', s.owner.name], ...(s.amount ? [['Stands for', `${currency} ${amount(s.amount)}`] as [string, string]] : []), ...(s.taken_on ? [['Taken on', fullDay(s.taken_on)] as [string, string]] : []),
          ...(s.ended_on ? [[s.state === 'sold' ? 'Sold on' : 'Given back on', fullDay(s.ended_on)] as [string, string]] : []), ...(s.buyer ? [['Buyer', s.buyer] as [string, string]] : []),
          ...(s.sale ? parts(s.sale, currency) : []),
        ]} />
        {free && !a.may_take && <Note>It can be taken after the decision to take the security or to go to court.</Note>}
        {!way && !a.late.waits && (
          <div className="row">
            {free && a.may_take && makes('recovery.security.take') && <Button look="main" onClick={() => setWay('take')}>Take it</Button>}
            {s.state === 'taken' && makes('recovery.security.sell') && <Button look="main" onClick={() => setWay('sell')}>Sell it</Button>}
            {s.state === 'taken' && makes('recovery.security.take') && <Button onClick={() => setWay('return')}>Give it back</Button>}
          </div>
        )}
      </Card>
      {act === 'take' && <Take {...known} />}
      {act === 'return' && <Return {...known} />}
      {act === 'sell' && <Sell {...known} />}
    </>
  );
}

const parts = (s: Schemas['SecuritySale'], currency: string): [string, string][] => [
  ['Price', `${currency} ${amount(s.price)}`], ['Costs', `${currency} ${amount(s.costs)}`], ['Pays the loan', `${currency} ${amount(s.to_loan)}`], ['Goes back to the owner', `${currency} ${amount(s.back)}`],
];

type Act = Known & { s: Security; close: () => void };
const take = 'recovery.security.take';

function Take({ a, done, s, close }: Act) {
  const { id } = a.late.loan;
  const address = `/securities/${s.item}/taking`;
  const { f, set } = useForm({ note: '' }, take, address);
  const [files, setFiles] = useState<FileFacts[]>(() => corrected(take, address)?.files ?? []);
  const saving = useSaving(take, address);
  return (
    <Form title={`Take: ${s.name}`} right={take} saving={saving} fields={['note', 'files']} onCancel={close} onSave={async () => {
      const body = { version: s.version, note: f.note.trim(), files: files.map((x) => x.id) };
      if (await saving.save({ id, item: s.item, ...body }, (header) => core.POST('/late-loans/{id}/securities/{item}/taking', { params: { path: { id, item: s.item }, header }, body }))) done();
    }}>
      <TextArea label="Where it is, and who saw it" required maxLength={1000} value={f.note} onChange={(e) => set('note', e.target.value)} problem={saving.at('note')} />
      <Fields><FilesField label="Photos and papers" value={files} onChange={setFiles} problem={saving.at('files')} /></Fields>
    </Form>
  );
}

function Return({ a, done, s, close }: Act) {
  const { id } = a.late.loan;
  const address = `/securities/${s.item}/return`;
  const { f, set } = useForm({ reason: '' }, take, address);
  const saving = useSaving(take, address);
  return (
    <Form title={`Give back: ${s.name}`} right={take} saving={saving} fields={['reason']} onCancel={close} onSave={async () => {
      const body = { version: s.version, reason: f.reason.trim() };
      if (await saving.save({ id, item: s.item, ...body }, (header) => core.POST('/late-loans/{id}/securities/{item}/return', { params: { path: { id, item: s.item }, header }, body }))) done();
    }}>
      <TextArea label="Why" required maxLength={1000} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={saving.at('reason')} />
    </Form>
  );
}

/** The money pays the costs and the loan. What is left stays with the owner. */
function Sell({ a, done, s, close }: Act) {
  const right = 'recovery.security.sell';
  const { id, currency } = a.late.loan;
  const { f, set } = useForm({ buyer: '', price: '', costs: '0', account_id: s.accounts[0]?.id ?? '' }, right, `/securities/${s.item}/`);
  const [files, setFiles] = useState<FileFacts[]>(() => corrected(right, `/securities/${s.item}/`)?.files ?? []);
  const saving = useSaving(right, `/securities/${s.item}/`);
  const price = useCalm(typed(f.price));
  const costs = useCalm(typed(f.costs));
  const result = useLoad<Schemas['SecuritySale']>(JSON.stringify([price, costs]), async (signal) => (/\d/.test(price) && /\d/.test(costs) ? core.GET('/late-loans/{id}/securities/{item}/sale', { params: { path: { id, item: s.item }, query: { price, costs } }, signal }) : {}));
  if (s.accounts.length === 0) return <Card title={`Sell: ${s.name}`}><Note tone="wait">{s.owner.name} has no active savings account in {currency}. Open one first, because the money comes in there.</Note><div className="row"><Button onClick={close}>Close</Button></div></Card>;
  return (
    <Form title={`Sell: ${s.name}`} right={right} saving={saving} fields={['buyer', 'price', 'costs', 'account_id', 'files']} onCancel={close} onSave={async () => {
      const body = { version: s.version, buyer: f.buyer.trim(), price: typed(f.price), costs: typed(f.costs), account_id: f.account_id, files: files.map((x) => x.id) };
      if (await saving.save({ id, item: s.item, ...body }, (header) => core.POST('/late-loans/{id}/securities/{item}/sale', { params: { path: { id, item: s.item }, header }, body }))) done();
    }}>
      <Fields>
        <TextField label="Buyer" required maxLength={200} value={f.buyer} onChange={(e) => set('buyer', e.target.value)} problem={saving.at('buyer')} />
        <TextField label="Price" required inputMode="decimal" autoComplete="off" value={f.price} onChange={(e) => set('price', e.target.value)} problem={saving.at('price')} hint={currency} />
        <TextField label="Costs of the sale and the court" required inputMode="decimal" autoComplete="off" value={f.costs} onChange={(e) => set('costs', e.target.value)} problem={saving.at('costs')} />
        <SelectField label="Account of the owner" value={f.account_id} onChange={(e) => set('account_id', e.target.value)} options={s.accounts.map((x) => ({ value: x.id, name: `${x.number}, ${x.product}` }))} problem={saving.at('account_id')} />
        <FilesField label="Papers of the sale" value={files} onChange={setFiles} problem={saving.at('files')} />
      </Fields>
      {result.data && <Details items={parts(result.data, currency)} />}
      <Note tone="wait">A sale cannot be taken back. What is left after the costs and the loan stays in the account of the owner.</Note>
    </Form>
  );
}
