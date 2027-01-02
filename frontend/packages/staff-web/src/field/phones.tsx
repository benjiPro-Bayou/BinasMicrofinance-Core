'use client';

import { useState } from 'react';
import { Button, Card, Chip, Fields, Note, PageHead, SelectField, Table, Tabs, TextField, Tools, type Tone } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { typed } from '../amounts';
import { core } from '../core';
import { corrected } from '../correcting';
import { useForm, useFresh, useLoad, usePages, useSaving } from '../data';
import { useRights } from '../me';
import { Form, fullTime, Loaded, NewestFirst } from '../parts';

type Phone = Schemas['FieldPhone'];
type State = Schemas['FieldPhoneState'];
const approve = 'field.phone.approve';
const block = 'field.phone.block';
const rule = 'field.rule.save';
const states: Record<State, [string, Tone]> = { waiting: ['Waits', 'wait'], active: ['In use', 'good'], blocked: ['Blocked', 'bad'] };

/** The phones on which loan officers work outside, and how much they may do without a connection. */
export function FieldPhones() {
  const { sees } = useRights();
  const tabs = [...(sees('field.phone.view') ? [{ name: 'Phones', content: <Phones /> }] : []), ...(sees('field.rule.view') ? [{ name: 'Rules', content: <Rules /> }] : [])];
  const [open, setOpen] = useState(() => (corrected(rule) ? tabs.length - 1 : 0));
  return (
    <>
      <PageHead title="Field phones" crumb="Security" />
      <Tabs label="Field phones" open={open} onOpen={setOpen} items={tabs} />
    </>
  );
}

function Phones() {
  const { makes } = useRights();
  const [state, setState] = useState<State | ''>('');
  const [chosen, setChosen] = useState<{ phone: Phone; to: 'approve' | 'block' }>();
  const pages = usePages(state);
  const list = useLoad(`field phones ${state} ${pages.cursor}`, (signal) => core.GET('/field-phones', { params: { query: { state: state || undefined, cursor: pages.cursor, limit: 25 } }, signal }));
  useFresh(list.again);
  const close = () => setChosen(undefined);
  const done = () => { close(); list.again(); };
  return (
    <>
      <Tools><SelectField hideLabel label="State" value={state} onChange={(e) => setState(e.target.value as State | '')} options={[{ value: '', name: 'All phones' }, ...(Object.entries(states) as [State, [string, Tone]][]).map(([value, [name]]) => ({ value, name }))]} /></Tools>
      {chosen?.to === 'approve' && <LetIn key={chosen.phone.id} of={chosen.phone} close={close} done={done} />}
      {chosen?.to === 'block' && <Block key={chosen.phone.id} of={chosen.phone} close={close} done={done} />}
      <Table label="Field phones" rows={list.data?.items} rowKey={(p) => p.id} problem={list.problem?.text} empty="No phone here. A loan officer opens the field app and signs in, then the phone waits here." columns={[
        { name: 'Number', cell: (p) => <span className="num">F{p.number}</span> },
        { name: 'Loan officer', cell: (p) => <><strong>{p.user.name}</strong><br /><span className="soft">{p.office.name}</span></> },
        { name: 'Phone', cell: (p) => <>{p.model}<br /><span className="soft">{p.system}, app {p.app}</span></> },
        { name: 'Last contact', cell: (p) => fullTime(p.seen_at) },
        { name: 'State', cell: (p) => <><Chip tone={states[p.state][1]}>{states[p.state][0]}</Chip>{p.state === 'blocked' && <><br /><span className="soft">{p.reason}{p.reason && '. '}{p.erased_at ? `Erased ${fullTime(p.erased_at)}` : 'Not erased yet'}</span></>}</> },
        { name: '', cell: (p) => <span className="row">
          {p.state === 'waiting' && makes(approve) && <Button look="main" aria-label={`Let in F${p.number}`} onClick={() => setChosen({ phone: p, to: 'approve' })}>Let in</Button>}
          {p.state !== 'blocked' && makes(block) && <Button aria-label={`Block F${p.number}`} onClick={() => setChosen({ phone: p, to: 'block' })}>Block</Button>}
        </span> },
      ]} />
      {list.data && <NewestFirst pages={pages} next={list.data.next} />}
      <p className="soft">A blocked phone erases its data as soon as it has a connection. Until then the data is locked with the PIN of the officer.</p>
    </>
  );
}

function LetIn({ of, close, done }: { of: Phone; close: () => void; done: () => void }) {
  const saving = useSaving(approve);
  return (
    <Form title={`Let in the phone of ${of.user.name}`} right={approve} atOnce action="Let it in" saving={saving} fields={[]} onCancel={close} onSave={async () => {
      const body = { version: of.version };
      if (await saving.save({ id: of.id, ...body }, (header) => core.POST('/field-phones/{id}/approve', { params: { path: { id: of.id }, header }, body }))) done();
    }}>
      <p>{of.user.name} shows the number <strong className="num">F{of.number}</strong> on a {of.model}. Compare it with the phone in the hand of the officer, or call.</p>
      <Note>The phone that this officer used before is blocked, and its data is erased. Everything on it should be sent first.</Note>
    </Form>
  );
}

function Block({ of, close, done }: { of: Phone; close: () => void; done: () => void }) {
  const { f, set } = useForm({ reason: '' });
  const saving = useSaving(block);
  return (
    <Form title={`Block the phone of ${of.user.name}`} right={block} atOnce action="Block it" saving={saving} fields={['reason']} onCancel={close} onSave={async () => {
      const body = { version: of.version, reason: f.reason.trim() };
      if (!body.reason) return saving.miss('reason');
      if (await saving.save({ id: of.id, ...body }, (header) => core.POST('/field-phones/{id}/block', { params: { path: { id: of.id }, header }, body }))) done();
    }}>
      <Note tone="bad">This works at once and cannot be taken back. What was not sent from this phone is lost, so ask the officer for the last receipts.</Note>
      <Fields><TextField label="Reason" wide required maxLength={300} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={saving.at('reason')} hint="For example: lost on the way to the market" /></Fields>
    </Form>
  );
}

function Rules() {
  const now = useLoad('field rule', (signal) => core.GET('/field-rule', { signal }));
  return <Loaded from={now}>{(r) => <Rule key={r.version} of={r} done={now.again} />}</Loaded>;
}
function Rule({ of, done }: { of: Schemas['FieldRule']; done: () => void }) {
  const { f, set } = useForm({ most_cash: of.most_cash, offline_hours: String(of.offline_hours), lock_minutes: String(of.lock_minutes), password_days: String(of.password_days) }, rule);
  const saving = useSaving(rule);
  const number = (key: 'offline_hours' | 'lock_minutes' | 'password_days', label: string, hint: string) => <TextField label={label} inputMode="numeric" required value={f[key]} onChange={(e) => set(key, e.target.value)} problem={saving.at(key)} hint={hint} />;
  return (
    <Form right={rule} saving={saving} fields={['most_cash', 'offline_hours', 'lock_minutes', 'password_days']} onSave={async () => {
      const whole = (text: string) => (/^\d+$/.test(text.trim()) ? parseInt(text, 10) : -1);
      const body = { version: of.version, most_cash: typed(f.most_cash), offline_hours: whole(f.offline_hours), lock_minutes: whole(f.lock_minutes), password_days: whole(f.password_days) };
      for (const key of ['offline_hours', 'lock_minutes', 'password_days'] as const) if (body[key] < 0) return saving.miss(key);
      if (await saving.save(body, (header) => core.PUT('/field-rule', { params: { header }, body }))) done();
    }}>
      <Card title="Always so"><p>An officer has one phone. It is let in by somebody else, and it is opened with a PIN of 6 digits. What is on it is locked, and it is erased when the phone is blocked. Cash is booked when a teller has counted it.</p></Card>
      <Fields>
        <TextField label={`Most cash that an officer may carry, ${of.currency}`} inputMode="decimal" required value={f.most_cash} onChange={(e) => set('most_cash', e.target.value)} problem={saving.at('most_cash')} hint="Above this the app takes no more money" />
        {number('offline_hours', 'Hours without a connection', 'After this the app takes no more money until it had a connection')}
        {number('lock_minutes', 'Ask for the PIN again after', 'Minutes in which nobody touched the app')}
        {number('password_days', 'Ask for the password again after', 'Days')}
      </Fields>
    </Form>
  );
}
