'use client';

import { useState } from 'react';
import { Button, Card, CheckField, Chip, Fields, Note, SelectField, Table, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { corrected, keyAfter } from '@binas/staff-web/correcting';
import { useForm, useFresh, useLoad, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { newId } from '@binas/staff-web/new-id';
import { Form, fullDay } from '@binas/staff-web/parts';
import { count, purposes, Results, wayNames, Ways, Words, written, type Field, type Languages } from './words';

type Message = Schemas['AutomaticMessage'];
type When = Message['when'];
const [save, stop] = ['bulk.automatic.save', 'bulk.automatic.stop'];
const whens: Record<When, string> = { before_payment: 'Before a loan payment', before_deposit_end: 'Before a fixed deposit ends', after_joining: 'After somebody became a client', birthday: 'On the birthday', each_week: 'Each week', each_month: 'Each month', each_year: 'Each year' };
const days = ['Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday', 'Sunday'];
const months = ['January', 'February', 'March', 'April', 'May', 'June', 'July', 'August', 'September', 'October', 'November', 'December'];
const options = (names: string[]) => names.map((name, n) => ({ value: String(n + 1), name }));
const fields: Partial<Record<When, Field[]>> = {
  before_payment: [{ name: 'amount', text: 'the amount', sample: 'ETB 1,250.00' }, { name: 'date', text: 'the date', sample: '15 Jan 2027' }, { name: 'loan', text: 'the loan number', sample: '0001300000123' }],
  before_deposit_end: [{ name: 'date', text: 'the date', sample: '15 Jan 2027' }, { name: 'account', text: 'the account number', sample: '0001200000123' }],
};
const withDays = (when: When) => when === 'before_payment' || when === 'before_deposit_end' || when === 'after_joining';

function at(m: Message) {
  const when = withDays(m.when) ? `${whens[m.when]}, ${m.days} ${m.days === 1 ? 'day' : 'days'}`
    : m.when === 'each_week' ? `Each ${days[(m.weekday ?? 1) - 1]}` : m.when === 'each_month' ? `Each month on day ${m.day}` : m.when === 'each_year' ? `Each year on ${m.day} ${months[(m.month ?? 1) - 1]}` : whens[m.when];
  return `${when}, from ${m.at}`;
}

/** Messages that go out by themselves. Two persons agree to the message once, and then it goes to each client once per event. */
export function Automatic() {
  const { makes } = useRights();
  const list = useLoad('automatic messages', (signal) => core.GET('/automatic-messages', { signal }));
  useFresh(list.again);
  const sent = corrected(save);
  const [chosen, setChosen] = useState<string | undefined>(() => sent && keyAfter(sent.address, 'automatic-messages'));
  const [off, setOff] = useState<string>();
  const [shown, setShown] = useState<string>();
  const close = () => { setChosen(undefined); setOff(undefined); list.again(); };
  const of = (id?: string) => list.data?.items.find((m) => m.id === id);
  const [ending, seen] = [of(off), of(shown)];
  return (
    <>
      {makes(save) && !chosen && !off && <div className="row"><Button look="main" onClick={() => { setShown(undefined); setChosen('new'); }}>Add an automatic message</Button></div>}
      {chosen && list.data && <Write key={chosen} id={chosen} of={of(chosen)} languages={list.data.languages} close={close} />}
      {ending && <Stop key={ending.id} of={ending} done={close} cancel={() => setOff(undefined)} />}
      {seen && !chosen && !off && <Card title={`${seen.name}, the last thirty days`} right={<Button onClick={() => setShown(undefined)}>Close</Button>}><Results name={seen.name} rows={seen.results} /></Card>}
      <Table label="Automatic messages" rows={list.data?.items} rowKey={(m) => m.id} problem={list.problem?.text} empty="No automatic message yet." columns={[
        { name: 'Message', cell: (m) => m.name }, { name: 'When', cell: at },
        { name: 'Ways', cell: (m) => ['app' as const, ...m.ways].map((w) => wayNames[w]).join(', ') },
        { name: 'Last', cell: (m) => (m.last_on ? fullDay(m.last_on) : 'Never') },
        { name: 'Reached in 30 days', right: true, cell: (m) => count(m.reached) },
        { name: 'Status', cell: (m) => <>{m.active ? <Chip tone="good">On</Chip> : <Chip tone="off">Off</Chip>}{m.stopped_why && <small> {m.stopped_why}</small>}{m.waits && <small> Request {m.waits.number} waits</small>}</> },
        { name: '', cell: (m) => (
          <span className="row">
            <Button aria-label={`Results of ${m.name}`} onClick={() => { setOff(undefined); setChosen(undefined); setShown(m.id); }}>Results</Button>
            {makes(save) && <Button aria-label={`Change ${m.name}`} onClick={() => { setOff(undefined); setChosen(m.id); }}>Change</Button>}
            {makes(stop) && m.active && <Button aria-label={`Stop ${m.name}`} onClick={() => { setChosen(undefined); setOff(m.id); }}>Stop</Button>}
          </span>
        ) },
      ]} />
    </>
  );
}

function Write({ id: first, of: m, languages, close }: { id: string; of?: Message; languages: Languages; close: () => void }) {
  const [id] = useState(() => (first === 'new' ? newId() : first));
  const { f, set } = useForm({
    name: m?.name ?? '', when: m?.when ?? 'before_payment' as When, days: String(m?.days ?? 3), weekday: String(m?.weekday ?? 1), day: String(m?.day ?? 1), month: String(m?.month ?? 1), at: m?.at ?? '09:00',
    purpose: m?.purpose ?? 'notice' as Message['purpose'], ways: m?.ways ?? [], texts: m?.texts ?? [], active: m?.active ?? true,
  }, save);
  const saving = useSaving();
  const dated = f.when === 'each_month' || f.when === 'each_year';
  return (
    <Form title={m ? m.name : 'Add an automatic message'} right={save} saving={saving} fields={['name', 'days', 'weekday', 'day', 'month', 'at', 'ways', 'texts', 'title', 'body']} onCancel={close} onSave={async () => {
      const empty = !f.name.trim() ? 'name' : !f.at ? 'at' : withDays(f.when) && !String(f.days).trim() ? 'days' : dated && !String(f.day).trim() ? 'day' : undefined;
      if (empty) return saving.miss(empty);
      const body: Schemas['AutomaticMessageInput'] = {
        version: m?.version ?? 0, name: f.name, when: f.when, days: withDays(f.when) ? Number(f.days) : 0, at: f.at, purpose: f.purpose, ways: f.ways, texts: written(f.texts), active: f.active,
        ...(f.when === 'each_week' ? { weekday: Number(f.weekday) } : {}), ...(dated ? { day: Number(f.day) } : {}), ...(f.when === 'each_year' ? { month: Number(f.month) } : {}),
      };
      if (await saving.save({ id, ...body }, (header) => core.PUT('/automatic-messages/{id}', { params: { path: { id }, header }, body }))) close();
    }}>
      <Fields>
        <TextField label="Name for staff" required maxLength={100} autoComplete="off" value={f.name} onChange={(e) => set('name', e.target.value)} problem={saving.at('name')} hint="Clients do not see it" />
        <SelectField label="When" value={f.when} onChange={(e) => set('when', e.target.value as When)} options={Object.entries(whens).map(([value, name]) => ({ value, name }))} />
        {withDays(f.when) && <TextField label={f.when === 'after_joining' ? 'Days after' : 'Days before'} required inputMode="numeric" autoComplete="off" maxLength={2} value={f.days} onChange={(e) => set('days', e.target.value)} problem={saving.at('days')} />}
        {f.when === 'each_week' && <SelectField label="Day of the week" value={String(f.weekday)} onChange={(e) => set('weekday', e.target.value)} options={options(days)} problem={saving.at('weekday')} />}
        {dated && <TextField label="Day of the month" required inputMode="numeric" autoComplete="off" maxLength={2} value={f.day} onChange={(e) => set('day', e.target.value)} problem={saving.at('day')} hint="The last day when a month is shorter" />}
        {f.when === 'each_year' && <SelectField label="Month" value={String(f.month)} onChange={(e) => set('month', e.target.value)} options={options(months)} problem={saving.at('month')} />}
        <TextField label="Not before" required type="time" value={f.at} onChange={(e) => set('at', e.target.value)} problem={saving.at('at')} hint="Time of the head office" />
        <SelectField label="Kind" value={f.purpose} onChange={(e) => set('purpose', e.target.value as Message['purpose'])} options={purposes} />
      </Fields>
      <Words languages={languages} value={f.texts} onChange={(x) => set('texts', x)} saving={saving} fields={fields[f.when]} />
      <Ways value={f.ways} onChange={(x) => set('ways', x)} saving={saving} />
      <CheckField label="On" checked={f.active} onChange={(e) => set('active', e.target.checked)} />
      <p className="soft">It goes to every client that fits, once for each event or day. Each SMS costs money each time.</p>
    </Form>
  );
}

function Stop({ of: m, done, cancel }: { of: Message; done: () => void; cancel: () => void }) {
  const { f, set } = useForm({ reason: '' });
  const saving = useSaving();
  return (
    <Form title={`Stop ${m.name}`} right={stop} atOnce action="Stop it now" saving={saving} fields={['reason']} onCancel={cancel} onSave={async () => {
      if (!f.reason.trim()) return saving.miss('reason');
      if (await saving.save({ id: m.id, ...f }, (header) => core.POST('/automatic-messages/{id}/stop', { params: { path: { id: m.id }, header }, body: f }))) done();
    }}>
      <Fields><TextField label="Reason" required wide maxLength={300} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={saving.at('reason')} /></Fields>
      <Note>It sends nothing from now on. A second person looks at it afterwards, and switching it on again needs an approval.</Note>
    </Form>
  );
}
