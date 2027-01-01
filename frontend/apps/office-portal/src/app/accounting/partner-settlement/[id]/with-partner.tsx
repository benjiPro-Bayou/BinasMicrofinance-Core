'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, ButtonLink, Card, Chip, Fields, Note, PageHead, SelectField, Table, TextField, type Tone } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { isNothing, money, typed } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { corrected } from '@binas/staff-web/correcting';
import { useForm, useFresh, useLoad, useSaving } from '@binas/staff-web/data';
import { Can, useRights } from '@binas/staff-web/me';
import { Form, fullDay, fullTime, Loaded, SentForApproval } from '@binas/staff-web/parts';
import { pages, states } from '@binas/staff-web/outside/words';
import { FetchFile } from '../../fetch-file';
import { home, MadeList, useUnsettled } from '../partner-settlement';

const right = 'payments.settlement.make';
const solving = 'payments.difference.solve';
type Unsettled = Schemas['PartnerUnsettled'];
type Difference = Schemas['PartnerDifference'];
const settled: Record<Schemas['PartnerSettledWhat'], [name: string, way: string]> = {
  paid: ['Payments of our clients, with the part of the partner', 'We owe it'], given_back: ['Given back by the partner', 'The partner owes it'],
  came: ['Money that came for our clients', 'The partner owes it'], sent_back: ['Sent back to its sender', 'We owe it'],
};
const whats: Record<Difference['what'], [string, Tone]> = { missing: ['Not in their report', 'bad'], extra: ['Not with us', 'bad'], different: ['Another amount', 'wait'] };

export function WithPartner({ id }: { id: string }) {
  const partner = useLoad(`partner ${id} `, (signal) => core.GET('/partners/{id}', { params: { path: { id } }, signal }));
  return (
    <Loaded from={partner}>{({ partner: p }) => (
      <>
        <PageHead title={p.name} crumb={<Link href={home}>Partner settlement</Link>}>
          <Can make={solving}><ButtonLink href="/administration/all-organization/bulk-import/partner_report">Load a report</ButtonLink></Can>
        </PageHead>
        <Open id={id} />
        <h2>Their reports and our payments</h2>
        {p.state === 'on' && <Can make={solving}><Fetch id={id} name={p.name} /></Can>}
        <Differences id={id} code={p.code} />
        <h2>Settlements</h2>
        <MadeList partner={id} />
      </>
    )}</Loaded>
  );
}

function Fetch({ id, name }: { id: string; name: string }) {
  const open = useUnsettled(id);
  return open.data?.fetches ? <p><FetchFile partner={id} kind="partner_report" name={name} /></p> : null;
}

function Open({ id }: { id: string }) {
  const { makes } = useRights();
  const sent = corrected(right, id)?.content.until as string | undefined;
  const [until, setUntil] = useState('');
  const [open, setOpen] = useState(!!sent);
  const moment = until ? new Date(until).toISOString() : undefined;
  const all = useUnsettled(id, moment);
  useFresh(all.again);
  return (
    <Loaded from={all}>{(u) => (
      <>
        <Card title="Open between us" right={<strong className="num">{isNothing(u.net) ? 'Nothing' : `${u.we_pay ? 'We pay' : 'The partner pays'} ${money({ currency: u.currency, amount: u.net })}`}</strong>}>
          <Table label="Open between us" rows={u.lines} rowKey={(l) => l.what} empty="Nothing is open." columns={[
            { name: 'What', cell: (l) => settled[l.what][0] },
            { name: 'Direction', cell: (l) => settled[l.what][1] },
            { name: 'Payments', right: true, cell: (l) => l.pieces },
            { name: 'Amount', right: true, cell: (l) => money({ currency: u.currency, amount: l.amount }) },
          ]} />
          {!isNothing(u.commission) && <p>We keep <strong className="num">{money({ currency: u.currency, amount: u.commission })}</strong> of the bills as our commission.</p>}
          {!isNothing(u.commission_apart) && <p>The biller pays us <strong className="num">{money({ currency: u.currency, amount: u.commission_apart })}</strong> commission apart from this.</p>}
          {!open && <Fields><TextField label="Only up to this time" type="datetime-local" value={until} onChange={(e) => setUntil(e.target.value)} hint="Empty means everything until now" /></Fields>}
        </Card>
        {u.waits && !open ? <Note tone="wait"><SentForApproval of={u.waits} /></Note> : u.lines.length > 0 && makes(right) && (open
          ? <Settle id={id} of={u} done={() => { setOpen(false); all.again(); }} close={() => setOpen(false)} />
          : <div><Button look="main" onClick={() => setOpen(true)}>Settle it</Button></div>)}
      </>
    )}</Loaded>
  );
}

function Settle({ id, of: now, done, close }: { id: string; of: Unsettled; done: () => void; close: () => void }) {
  // The sums that the form began with. What ends meanwhile belongs to the next one.
  const [u] = useState(now);
  const { f, set } = useForm({ moved: u.net, reference: '', note: '' }, right, id);
  const saving = useSaving(right, id);
  return (
    <Form title="Settle it" right={right} saving={saving} fields={['moved', 'reference', 'note']} onCancel={close} onSave={async () => {
      const body = { until: u.until, net: u.net, we_pay: u.we_pay, moved: typed(f.moved), reference: f.reference.trim(), note: f.note.trim() || undefined };
      if (!body.moved) return saving.miss('moved');
      if (!body.reference) return saving.miss('reference');
      if (await saving.save(body, (header) => core.POST('/partners/{id}/settlements', { params: { path: { id }, header }, body }))) done();
    }}>
      {u.differences > 0 && <Note tone="wait">The reports of this partner still have differences. Solve them first, or the transfer may not fit.</Note>}
      <p>{u.we_pay ? 'We pay' : 'The partner pays'} <strong className="num">{money({ currency: u.currency, amount: u.net })}</strong>, for all that ended until {fullTime(u.until)}.</p>
      <Fields>
        <TextField label={`What the bank moved, in ${u.currency}`} required inputMode="decimal" autoComplete="off" value={f.moved} onChange={(e) => set('moved', e.target.value)} problem={saving.at('moved')} hint="Any difference waits on its own account until somebody knows why" />
        <TextField label="Number of the transfer at our bank" required maxLength={60} value={f.reference} onChange={(e) => set('reference', e.target.value)} problem={saving.at('reference')} hint="One transfer is written down once" />
        <TextField label="Note" wide maxLength={300} value={f.note} onChange={(e) => set('note', e.target.value)} problem={saving.at('note')} />
      </Fields>
      <Note>This page sends nothing to the bank. It writes down what the bank did.</Note>
    </Form>
  );
}

function Differences({ id, code }: { id: string; code: string }) {
  const { makes } = useRights();
  const sent = corrected(solving, id)?.content.id as string | undefined;
  const [chosen, setChosen] = useState(sent);
  const all = useLoad(`partner differences ${id}`, (signal) => core.GET('/partners/{id}/differences', { params: { path: { id } }, signal }));
  useFresh(all.again);
  return (
    <Loaded from={all}>{(d) => {
      const one = d.items.find((x) => x.id === chosen);
      const sum = (text?: string) => (text ? money({ currency: d.currency, amount: text }) : '');
      if (!d.lines) return <Note>No report was loaded yet. In the file, this partner is called {code}.</Note>;
      return (
        <div className="stack">
          <p>Reports from {fullDay(d.first!)} to {fullDay(d.last!)}, {d.lines} lines. {d.count === 0 ? 'Everything fits.' : ''}</p>
          {d.count > d.items.length && <Note tone="wait">There are {d.count} differences. The first {d.items.length} are here. Perhaps a whole report is missing.</Note>}
          {d.items.length > 0 && <Table label="Differences" rows={d.items} rowKey={(x) => x.id} columns={[
            { name: 'Reference', cell: (x) => (x.payment ? <><Link className="num" href={x.kind === 'arrival' ? pages.arrival(x.payment) : pages.payment(x.payment)}>{x.reference}</Link>{x.our_reference && x.our_reference !== x.reference && <small>, ours {x.our_reference}</small>}</> : <span className="num">{x.reference}</span>) },
            { name: 'Day', cell: (x) => <span className="whole">{fullDay(x.day)}</span> },
            { name: 'What', cell: (x) => <><Chip tone={whats[x.what][1]}>{whats[x.what][0]}</Chip>{x.state && <small> We have it as: {states[x.state][0]}</small>}{x.about && <small> {x.about}</small>}</> },
            { name: 'Direction', cell: (x) => (x.side === 'out' ? 'Went out' : 'Came in') },
            { name: 'With us', right: true, cell: (x) => sum(x.ours) },
            { name: 'In the report', right: true, cell: (x) => sum(x.theirs) },
            { name: '', cell: (x) => makes(solving) && <Button aria-label={`Solve ${x.reference}`} onClick={() => setChosen(x.id)}>Solve</Button> },
          ]} />}
          {one && <Solve key={one.id} id={id} of={one} done={() => { setChosen(undefined); all.again(); }} close={() => setChosen(undefined)} />}
          {d.solved.length > 0 && <Table label="Solved" rows={d.solved} rowKey={(x) => x.id} columns={[
            { name: 'Solved', cell: (x) => <span className="num">{x.reference}</span> }, { name: 'What', cell: (x) => whats[x.what][0] }, { name: 'What it was', cell: (x) => x.note }, { name: 'By', cell: (x) => <>{x.by}<small>, {fullTime(x.at)}</small></> },
          ]} />}
        </div>
      );
    }}</Loaded>
  );
}

const found = ['They correct it in the next report', 'It belongs to another bank', 'Our record was wrong, see the note'];
function Solve({ id, of: x, done, close }: { id: string; of: Difference; done: () => void; close: () => void }) {
  const { f, set } = useForm({ note: '' }, solving, id);
  const saving = useSaving(solving, id);
  return (
    <Form title={`Solve ${x.reference}`} right={solving} saving={saving} fields={['note']} onCancel={close} onSave={async () => {
      if (!f.note.trim()) return saving.miss('note');
      const body = { id: x.id, what: x.what, note: f.note };
      if (await saving.save(body, (header) => core.POST('/partners/{id}/differences', { params: { path: { id }, header }, body }))) done();
    }}>
      <Fields>
        <SelectField label="Often it is" value="" onChange={(e) => e.target.value && set('note', e.target.value)} options={[{ value: '', name: 'Choose, or write it yourself' }, ...found.map((name) => ({ value: name, name }))]} />
        <TextField label="What it was" required wide maxLength={300} value={f.note} onChange={(e) => set('note', e.target.value)} problem={saving.at('note')} />
      </Fields>
      <Note>This moves no money. When money has to move, give the payment back or make an entry.</Note>
    </Form>
  );
}
