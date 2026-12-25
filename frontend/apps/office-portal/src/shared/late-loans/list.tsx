'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, Chip, Fields, Figures, FindField, PageHead, SearchBox, SelectField, Table, Tabs, TextField, Tools, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { corrected } from '@binas/staff-web/correcting';
import { findOffices, findStaff, useCalm, useForm, useFresh, useLoad, usePages, useSaving } from '@binas/staff-web/data';
import { some } from '@binas/staff-web/loans/words';
import { useRights } from '@binas/staff-web/me';
import { Form, fullDay, Loaded, NewestFirst } from '@binas/staff-web/parts';
import { home, letters, options, promiseStates, steps, ways, whos, type LateLoan } from './words';

type Which = 'todo' | 'late' | 'lost';
const lists: Record<Which, string> = { todo: 'To do now', late: 'All that are late', lost: 'Written off, still owed' };
type Step = Schemas['RecoveryStepWhat'];

export function LateLoans() {
  const { sees } = useRights();
  const [open, setOpen] = useState(() => (corrected('recovery.rule.save') ? 3 : 0));
  const { data: n, again } = useLoad('late numbers', (signal) => core.GET('/late-loans/numbers', { signal }));
  useFresh(again);
  return (
    <>
      <PageHead title="Late loans" crumb="Loans" />
      <Figures items={[
        { name: 'Late loans', value: n ? String(n.late) : '…' },
        { name: 'To do now', value: n ? String(n.to_do) : '…', note: n?.over ? `${n.over} past the last day` : undefined },
        { name: 'Promises for today', value: n ? String(n.promises) : '…', note: n ? `This month ${n.kept} kept, ${n.broken ?? 0} not` : undefined },
        { name: 'Wait for a decision', value: n ? String(n.decisions) : '…' },
      ]} />
      <Tabs label="Late loans" open={open} onOpen={setOpen} items={[
        { name: 'Loans', content: <List /> }, { name: 'Promises to pay', content: <Promises /> }, { name: 'Letters', content: <Letters /> },
        ...(sees('recovery.rule.view') ? [{ name: 'Steps by days late', content: <Rule /> }] : []),
      ]} />
    </>
  );
}

const next = (l: LateLoan) => (l.step ? <>{steps[l.step.what]}{l.broken > 0 && <><br /><span className="soft">{some(l.broken, 'promise')} not kept</span></>}{l.waits && <><br /><Chip tone="wait">Waits for a second person</Chip></>}</> : l.lost ? 'Collect what is owed' : '');

function List() {
  const [text, setText] = useState('');
  const [which, setWhich] = useState<Which>('todo');
  const [step, setStep] = useState<Step | ''>('');
  const [office, setOffice] = useState<Choice>();
  const [officer, setOfficer] = useState<Choice>();
  const query = { list: which, search: useCalm(text) || undefined, step: step || undefined, below: office?.id, officer: officer?.id, limit: 25 };
  const key = JSON.stringify(query);
  const pages = usePages(key);
  const list = useLoad(`${key}${pages.cursor}`, (signal) => core.GET('/late-loans', { params: { query: { ...query, cursor: pages.cursor } }, signal }));
  const today = useLoad('system', (signal) => core.GET('/system', { signal })).data?.business_date;
  return (
    <>
      <Tools>
        <SearchBox label="Loan or client" value={text} onChange={setText} />
        <SelectField hideLabel label="Which" value={which} onChange={(e) => setWhich(e.target.value as Which)} options={options(lists)} />
        <SelectField hideLabel label="Next step" value={step} onChange={(e) => setStep(e.target.value as Step)} options={[{ value: '', name: 'Any step' }, ...options(steps).filter((s) => s.value !== 'message')]} />
        <FindField hideLabel label="Loan officer" placeholder="All loan officers" value={officer} onChange={setOfficer} find={findStaff} />
        <FindField hideLabel label="Office" placeholder="All my offices" value={office} onChange={setOffice} find={findOffices} />
      </Tools>
      <Table label="Late loans" rows={list.data?.items} rowKey={(l) => l.loan.id} problem={list.problem?.text} empty={which === 'todo' ? 'Nothing to do now.' : 'No late loan fits this search.'} columns={[
        { name: 'Client', cell: (l) => <><Link href={`${home}/${l.loan.id}`}>{l.loan.client.name}</Link><br /><span className="num soft">{l.loan.number}</span></> },
        { name: 'Late', cell: (l) => <Chip tone={l.lost || l.loan.late_days > 30 ? 'bad' : 'wait'}>{l.lost ? 'Written off' : some(l.loan.late_days, 'day')}</Chip> },
        { name: which === 'lost' ? 'Still owed' : 'Past due', right: true, cell: (l) => <strong>{l.loan.currency} {amount(l.owes ?? l.loan.late)}</strong> },
        { name: 'Next step', cell: (l) => next(l) },
        { name: 'Until', cell: (l) => l.step && <>{fullDay(l.step.before)}{today && l.step.before < today && <><br /><Chip tone="bad">Too late</Chip></>}</> },
        { name: 'Who', cell: (l) => <>{l.step?.who === 'officer' || !l.step ? l.loan.officer.name : whos[l.step.who]}{l.step && l.step.who !== 'officer' && <><br /><span className="soft">{l.loan.officer.name}</span></>}</> },
        { name: 'Promise', cell: (l) => l.promise && <>{amount(l.promise.amount)}<br /><span className="soft">on {fullDay(l.promise.pay_on)}</span></> },
        { name: 'Office', cell: (l) => l.loan.office.name },
      ]} />
      {list.data && <NewestFirst pages={pages} next={list.data.next} order={which === 'todo' ? 'What must be done first on top' : undefined} />}
      <p className="soft">Nobody calls or visits a client at night, and nobody talks about the loan with other people.</p>
    </>
  );
}

type PromiseState = Schemas['PromiseState'];
function Promises() {
  const [state, setState] = useState<PromiseState | ''>('waiting');
  const pages = usePages(state);
  const list = useLoad(`promises ${state}${pages.cursor}`, (signal) => core.GET('/late-loans/promises', { params: { query: { state: state || undefined, limit: 25, cursor: pages.cursor } }, signal }));
  return (
    <>
      <Tools><SelectField hideLabel label="State" value={state} onChange={(e) => setState(e.target.value as PromiseState)} options={[{ value: '', name: 'All promises' }, ...options(promiseStates)]} /></Tools>
      <PromiseTable rows={list.data?.items} problem={list.problem?.text} />
      {list.data && <NewestFirst pages={pages} next={list.data.next} order={state === 'waiting' ? 'The next day first' : 'The last day first'} />}
      <p className="soft">The night compares each promise with what was paid since it was made.</p>
    </>
  );
}

export const PromiseTable = ({ rows, problem, alone }: { rows?: Schemas['Promise'][]; problem?: string; alone?: boolean }) => (
  <Table label="Promises to pay" rows={rows} rowKey={(p) => p.id} problem={problem} empty="No promise here." columns={[
    ...(alone ? [] : [{ name: 'Client', cell: (p: Schemas['Promise']) => <><Link href={`${home}/${p.loan}`}>{p.client.name}</Link><br /><span className="num soft">{p.number}</span></> }]),
    { name: 'Made on', cell: (p) => fullDay(p.made_on) }, { name: 'Pay on', cell: (p) => fullDay(p.pay_on) }, { name: 'Promised', right: true, cell: (p) => `${p.currency} ${amount(p.amount)}` },
    { name: 'Paid', right: true, cell: (p) => p.paid && amount(p.paid) }, { name: 'State', cell: (p) => <Chip tone={promiseStates[p.state][1]}>{promiseStates[p.state][0]}</Chip> },
  ]} />
);

function Letters() {
  const pages = usePages('letters');
  const list = useLoad(`letters ${pages.cursor}`, (signal) => core.GET('/late-loans/letters', { params: { query: { limit: 25, cursor: pages.cursor } }, signal }));
  return (
    <>
      <Table label="Letters" rows={list.data?.items} rowKey={(l) => l.id} problem={list.problem?.text} empty="No letter went out yet." columns={[
        { name: 'Letter', cell: (l) => letters[l.letter] }, { name: 'Client', cell: (l) => <><Link href={`${home}/${l.loan}`}>{l.client.name}</Link><br /><span className="num soft">{l.number}</span></> },
        { name: 'To', cell: (l) => l.to.name }, { name: 'Sent on', cell: (l) => fullDay(l.on) }, { name: 'How', cell: (l) => ways[l.way] }, { name: 'By', cell: (l) => l.by },
      ]} />
      {list.data && <NewestFirst pages={pages} next={list.data.next} />}
    </>
  );
}

const right = 'recovery.rule.save';
function Rule() {
  const rule = useLoad('late rule', (signal) => core.GET('/late-loans/rule', { signal }));
  return <Loaded from={rule}>{(r) => <Steps key={r.version} of={r} done={rule.again} />}</Loaded>;
}

type Line = { days: string; what: Step; who: Schemas['RecoveryStepWho']; within: string };
const lineOf = (s: Schemas['LateStepRule']): Line => ({ days: String(s.days), what: s.what, who: s.who, within: String(s.within) });

function Steps({ of, done }: { of: Schemas['LateLoanRule']; done: () => void }) {
  const { f, set } = useForm({ steps: of.steps, broken: String(of.broken), from: of.from, until: of.until }, right);
  const [lines, setLines] = useState<Line[]>(() => f.steps.map(lineOf));
  const saving = useSaving(right);
  const change = (n: number, more: Partial<Line>) => setLines((now) => now.map((l, i) => (i === n ? { ...l, ...more } : l)));
  return (
    <Form title="Steps by days late" right={right} saving={saving} fields={['steps.', 'broken', 'from', 'until']} onSave={async () => {
      const body = { version: of.version, broken: Number(f.broken), from: f.from, until: f.until, steps: lines.map((l) => ({ days: Number(l.days), what: l.what, who: l.who, within: Number(l.within) })) };
      if (await saving.save(body, (header) => core.PUT('/late-loans/rule', { params: { header }, body }))) done();
    }}>
      {lines.map((l, n) => (
        <fieldset key={n} className="line">
          <legend className="vh">Step {n + 1}</legend>
          <Fields>
            <TextField label="Days late" inputMode="numeric" required value={l.days} onChange={(e) => change(n, { days: e.target.value })} problem={saving.at(`steps.${n}.days`)} />
            <SelectField label="Step" value={l.what} onChange={(e) => change(n, { what: e.target.value as Step, who: e.target.value === 'message' ? 'system' : l.who === 'system' ? 'officer' : l.who })} options={options(steps)} />
            <SelectField label="Who" value={l.who} onChange={(e) => change(n, { who: e.target.value as Line['who'] })} options={options(whos).filter((w) => (l.what === 'message') === (w.value === 'system'))} problem={saving.at(`steps.${n}.who`)} />
            <TextField label="Days for it" inputMode="numeric" required value={l.within} onChange={(e) => change(n, { within: e.target.value })} problem={saving.at(`steps.${n}.within`)} />
          </Fields>
          {lines.length > 1 && <div className="row"><Button aria-label={`Remove step ${n + 1}`} onClick={() => setLines((now) => now.filter((_, i) => i !== n))}>Remove</Button></div>}
        </fieldset>
      ))}
      <div className="row"><Button onClick={() => setLines((now) => [...now, { days: String(Number(now.at(-1)?.days ?? 0) + 30), what: 'call', who: 'officer', within: '5' }])}>Add a step</Button></div>
      <Fields>
        <TextField label="Broken promises" inputMode="numeric" required value={f.broken} onChange={(e) => set('broken', e.target.value)} problem={saving.at('broken')} hint="After so many the branch manager decides" />
        <TextField label="Calls and visits from" type="time" required value={f.from} onChange={(e) => set('from', e.target.value)} problem={saving.at('from')} />
        <TextField label="Until" type="time" required value={f.until} onChange={(e) => set('until', e.target.value)} problem={saving.at('until')} hint="A contact at another time is marked" />
      </Fields>
      <p className="soft">New steps count from the next night. When a part of the late money is paid, the later steps come again.</p>
    </Form>
  );
}
