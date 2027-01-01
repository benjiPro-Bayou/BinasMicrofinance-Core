'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, Chip, Details, Fields, FindField, Note, Pills, SelectField, Table, TextField, type Choice } from '@binas/ui-web';
import { amount, money, typed } from '../amounts';
import { core } from '../core';
import { corrected, keyAfter } from '../correcting';
import { findStaff, useForm, useFresh, useLoad, usePages, useSaving } from '../data';
import { newId } from '../new-id';
import { useRights } from '../me';
import { Form, fullDay, Loaded, NewestFirst, SentForApproval } from '../parts';
import { outcomes, pages, reasons, type Dispute } from './words';

const right = 'payments.dispute.save';
const options = <T extends string>(of: Record<T, string>) => [{ value: '', name: 'Choose' }, ...(Object.entries(of) as [T, string][]).map(([value, name]) => ({ value, name }))];
const State = ({ of: d }: { of: Dispute }) => (d.outcome ? <Chip>{outcomes[d.outcome]}</Chip> : d.late ? <Chip tone="bad">Late</Chip> : <Chip tone="wait">Open</Chip>);

/** Questions between us and partners, those with the first last day on top. */
export function DisputeList({ partner }: { partner?: string }) {
  const [which, setWhich] = useState<'open' | 'closed'>('open');
  const key = `disputes ${partner} ${which}`;
  const turn = usePages(key);
  const list = useLoad(`${key} ${turn.cursor}`, (signal) => core.GET('/partner-disputes', { params: { query: { partner, closed: which === 'closed', cursor: turn.cursor, limit: 20 } }, signal }));
  useFresh(list.again);
  return (
    <>
      <Pills label="Which ones" value={which} onChange={setWhich} options={[{ value: 'open', name: 'Open' }, { value: 'closed', name: 'Ended' }]} />
      <Table label="Disputes" rows={list.data?.items} rowKey={(d) => d.id} problem={list.problem?.text} empty="None here." columns={[
        { name: 'Payment', cell: (d) => <Link className="num" href={pages.dispute(d.id)}>{d.reference}</Link> },
        { name: 'What it is about', cell: (d) => <>{reasons[d.reason]}<small>, {d.raised_by === 'us' ? 'from us' : 'from the partner'}</small></> },
        { name: 'Partner', cell: (d) => d.partner.name },
        { name: 'Amount', right: true, cell: (d) => money(d) },
        { name: 'Last day', cell: (d) => <span className="whole">{fullDay(d.last_date)}</span> },
        { name: 'Looks after it', cell: (d) => d.owner.name },
        { name: 'Status', cell: (d) => <><State of={d} />{d.waits && <small> Request {d.waits.number} waits</small>}</> },
      ]} />
      <NewestFirst pages={turn} next={list.data?.next} order="The first last day on top" />
    </>
  );
}

/** One dispute with its last day, and how it ended. */
export function OneDispute({ id }: { id: string }) {
  const { makes } = useRights();
  const one = useLoad(`dispute ${id}`, (signal) => core.GET('/partner-disputes/{id}', { params: { path: { id } }, signal }));
  useFresh(one.again);
  return (
    <Loaded from={one}>{(d) => (
      <div className="stack">
        <div className="row"><State of={d} /></div>
        <Details items={[
          ['Payment', <Link key="p" className="num" href={d.payment ? pages.payment(d.payment) : pages.arrival(d.arrival!)}>{d.reference}</Link>], ['Partner', d.partner.name], ['Office', d.office.name], ['Raised by', d.raised_by === 'us' ? 'Us' : 'The partner'],
          ['What it is about', reasons[d.reason]], ['Amount', money(d)], ['What happened', d.about], ['Reference of the partner', d.partner_reference ?? 'None'], ['Opened', fullDay(d.opened_on)], ['Last day', fullDay(d.last_date)], ['Looks after it', d.owner.name],
          ...(d.outcome ? [['How it ended', `${outcomes[d.outcome]}, ${fullDay(d.closed_on!)}`], ['Note', d.outcome_note ?? '']] as [string, string][] : []),
        ]} />
        {d.waits ? <Note tone="wait"><SentForApproval of={d.waits} /></Note> : !d.outcome && makes(right) && <><Change key={`change ${d.version}`} of={d} done={one.again} /><End key={`end ${d.version}`} of={d} done={one.again} /></>}
      </div>
    )}</Loaded>
  );
}

function Change({ of: d, done }: { of: Dispute; done: () => void }) {
  // A request about how it ended has the other form.
  const address = corrected(right, '/close') ? 'none' : `/partner-disputes/${d.id}`;
  const { f, set } = useForm({ last_date: d.last_date, owner: d.owner as Choice | undefined, partner_reference: d.partner_reference ?? '' }, right, address);
  const saving = useSaving(right, address);
  return (
    <Form title="Last day and who looks after it" right={right} saving={saving} fields={['last_date', 'owner_id', 'partner_reference']} onSave={async () => {
      if (!f.last_date) return saving.miss('last_date');
      if (!f.owner) return saving.miss('owner_id');
      const body = { version: d.version, last_date: f.last_date, owner_id: f.owner.id, partner_reference: f.partner_reference.trim() || undefined };
      if (await saving.save(body, (header) => core.PUT('/partner-disputes/{id}', { params: { path: { id: d.id }, header }, body }))) done();
    }}>
      <Fields>
        <TextField label="Last day" type="date" required value={f.last_date} onChange={(e) => set('last_date', e.target.value)} problem={saving.at('last_date')} />
        <FindField label="Looks after it" required value={f.owner} onChange={(c) => set('owner', c)} find={findStaff} problem={saving.at('owner_id')} hint="From the office or one above it" />
        <TextField label="Reference of the partner" maxLength={60} value={f.partner_reference} onChange={(e) => set('partner_reference', e.target.value)} problem={saving.at('partner_reference')} />
      </Fields>
    </Form>
  );
}

function End({ of: d, done }: { of: Dispute; done: () => void }) {
  const address = `/partner-disputes/${d.id}/close`;
  const { f, set } = useForm({ outcome: '', note: '' }, right, address);
  const saving = useSaving(right, address);
  return (
    <Form title="How it ended" right={right} saving={saving} fields={['outcome', 'note']} onSave={async () => {
      if (!f.outcome) return saving.miss('outcome');
      if (!f.note.trim()) return saving.miss('note');
      const body = { version: d.version, outcome: f.outcome as NonNullable<Dispute['outcome']>, note: f.note };
      if (await saving.save(body, (header) => core.POST('/partner-disputes/{id}/close', { params: { path: { id: d.id }, header }, body }))) done();
    }}>
      <Fields>
        <SelectField label="What became of it" required value={f.outcome} onChange={(e) => set('outcome', e.target.value)} problem={saving.at('outcome')} options={options(outcomes)} />
        <TextField label="What was agreed" required wide maxLength={300} value={f.note} onChange={(e) => set('note', e.target.value)} problem={saving.at('note')} />
      </Fields>
      <Note>This moves no money. Write down money that came back with the payment itself.</Note>
    </Form>
  );
}

type About = { payment?: string; arrival?: string; currency: string; most: string };

/** The disputes about one payment, and the form that opens one. */
export function DisputesAbout(of: About) {
  const about = of.payment ?? of.arrival!;
  const { sees, makes } = useRights();
  const [open, setOpen] = useState(() => !!corrected(right));
  const list = useLoad(`disputes about ${about} ${sees('payments.dispute.view')}`, async (signal) => (sees('payments.dispute.view') ? core.GET('/partner-disputes', { params: { query: { about, limit: 20 } }, signal }) : { data: { items: [] } }));
  useFresh(list.again);
  const items = list.data?.items ?? [];
  return (
    <div className="no-print stack">
      {items.length > 0 && <Table label="Disputes" rows={items} rowKey={(d) => d.id} columns={[
        { name: 'What it is about', cell: (d) => <Link href={pages.dispute(d.id)}>{reasons[d.reason]}</Link> },
        { name: 'Amount', right: true, cell: (d) => money(d) },
        { name: 'Last day', cell: (d) => <span className="whole">{fullDay(d.last_date)}</span> },
        { name: 'Status', cell: (d) => <State of={d} /> },
      ]} />}
      {list.data && makes(right) && !items.some((d) => !d.outcome) && (open
        ? <Open {...of} done={() => { setOpen(false); list.again(); }} close={() => setOpen(false)} />
        : <div><Button onClick={() => setOpen(true)}>Open a dispute</Button></div>)}
    </div>
  );
}

function Open({ payment, arrival, currency, most, done, close }: About & { done: () => void; close: () => void }) {
  const [id] = useState(() => keyAfter(corrected(right)?.address, 'partner-disputes') ?? newId());
  const { f, set } = useForm({ raised_by: 'us' as Dispute['raised_by'], reason: '', amount: most, about: '', partner_reference: '', last_date: '', owner: undefined as Choice | undefined }, right);
  const saving = useSaving(right);
  const { at } = saving;
  return (
    <Form title="Open a dispute" right={right} saving={saving} fields={['raised_by', 'reason', 'amount', 'about', 'partner_reference', 'last_date', 'owner_id']} onCancel={close} onSave={async () => {
      for (const field of ['reason', 'amount', 'about', 'last_date'] as const) if (!f[field].trim()) return saving.miss(field);
      if (!f.owner) return saving.miss('owner_id');
      const body = { version: 0, payment, arrival, raised_by: f.raised_by, reason: f.reason as Dispute['reason'], amount: typed(f.amount), about: f.about, partner_reference: f.partner_reference.trim() || undefined, last_date: f.last_date, owner_id: f.owner.id };
      if (await saving.save(body, (header) => core.PUT('/partner-disputes/{id}', { params: { path: { id }, header }, body }))) done();
    }}>
      <Fields>
        <SelectField label="Raised by" required value={f.raised_by} onChange={(e) => set('raised_by', e.target.value as Dispute['raised_by'])} problem={at('raised_by')} options={[{ value: 'us', name: 'Us' }, { value: 'partner', name: 'The partner' }]} />
        <SelectField label="What it is about" required value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={at('reason')} options={options(reasons)} />
        <TextField label={`Amount in ${currency}`} required inputMode="decimal" value={f.amount} onChange={(e) => set('amount', e.target.value)} problem={at('amount')} hint={`At most ${amount(most)}`} />
        <TextField label="Last day" type="date" required value={f.last_date} onChange={(e) => set('last_date', e.target.value)} problem={at('last_date')} hint="As the contract with the partner says" />
        <FindField label="Looks after it" required value={f.owner} onChange={(c) => set('owner', c)} find={findStaff} problem={at('owner_id')} hint="From the office or one above it" />
        <TextField label="Reference of the partner" maxLength={60} value={f.partner_reference} onChange={(e) => set('partner_reference', e.target.value)} problem={at('partner_reference')} />
        <TextField label="What happened" required wide maxLength={300} value={f.about} onChange={(e) => set('about', e.target.value)} problem={at('about')} />
      </Fields>
    </Form>
  );
}
