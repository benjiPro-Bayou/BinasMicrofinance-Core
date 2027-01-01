'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, Card, CheckField, Chip, Fields, Figures, FindField, Note, PageHead, SearchBox, SelectField, Table, Tabs, TextField, Tools, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { typed } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { corrected } from '@binas/staff-web/correcting';
import { findOffices, useCalm, useForm, useFresh, useLoad, usePages, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { Form, fullTime, Loaded, NewestFirst } from '@binas/staff-web/parts';
import { alerts, happened, Number, options, phones, PhoneState, placeOfPhone, states } from './words';

const rule = 'devices.rule.save';
const online = 'paying.rule.save';
const look = 'devices.alert.look';

/** The phones of all clients: what needs a look, the list, and the rules. */
export function ClientPhones() {
  const { sees } = useRights();
  const { data: n, again } = useLoad('phone numbers', (signal) => core.GET('/client-phones/numbers', { signal }));
  useFresh(again);
  const tabs = [
    { name: 'Alerts', content: <Alerts done={again} /> }, { name: 'All phones', content: <All /> },
    ...(sees('devices.rule.view') ? [{ name: 'Rules', content: <Rules /> }] : []),
    ...(sees('paying.rule.view') ? [{ name: 'Online banking', content: <OnlineRules /> }] : []),
  ];
  const [open, setOpen] = useState(() => Math.max(0, tabs.findIndex((x) => (x.name === 'Rules' && corrected(rule)) || (x.name === 'Online banking' && corrected(online)))));
  return (
    <>
      <PageHead title="Client phones" crumb="Security" />
      <Figures items={[
        { name: 'Active phones', value: n ? String(n.active) : '…', note: 'Of clients with the app' },
        { name: 'New this week', value: n ? String(n.new_this_week) : '…', note: n && `${n.waiting} waiting for a check` },
        { name: 'Blocked', value: n ? String(n.blocked) : '…' },
        { name: 'Alerts', value: n ? String(n.alerts) : '…', note: 'To check' },
      ]} />
      <Tabs label="Client phones" open={open} onOpen={setOpen} items={tabs} />
    </>
  );
}

function Alerts({ done }: { done: () => void }) {
  const { makes } = useRights();
  const [looked, setLooked] = useState(false);
  const [at, setAt] = useState<Schemas['PhoneAlert']>();
  const pages = usePages(String(looked));
  const list = useLoad(`alerts ${looked} ${pages.cursor}`, (signal) => core.GET('/client-phones/alerts', { params: { query: { looked, cursor: pages.cursor, limit: 25 } }, signal }));
  const back = corrected(look);
  const now = at ?? list.data?.items.find((a) => back?.address.includes(a.id));
  return (
    <>
      <CheckField label="Show those that were looked at" checked={looked} onChange={(e) => { setLooked(e.target.checked); setAt(undefined); }} />
      <Table label="Alerts" rows={list.data?.items} rowKey={(a) => a.id} problem={list.problem?.text} empty={looked ? 'Nobody looked at an alert yet.' : 'No alert waits for a look.'} columns={[
        { name: 'Time', cell: (a) => fullTime(a.at) },
        { name: 'Alert', cell: (a) => alerts[a.kind] },
        { name: 'Phone', cell: (a) => <Link href={a.registration_id && a.kind !== 'many_clients' ? placeOfPhone(a.registration_id) : `${phones}/${a.phone_id}`}>{a.model} <Number last4={a.last4} /></Link> },
        { name: 'Client', cell: (a) => a.client?.name ?? '' },
        { name: 'Clients on it', right: true, cell: (a) => a.clients },
        { name: 'What happened', cell: (a) => happened[a.happened] },
        looked ? { name: 'Looked at', cell: (a) => <>{a.looked_by?.name}<br /><small>{a.note}</small></> }
          : { name: '', cell: (a) => (a.waits ? <Chip tone="wait">Request {a.waits.number} waits</Chip> : makes(look) && <Button aria-label={`Looked at ${alerts[a.kind]} ${a.last4}`} onClick={() => setAt(a)}>Looked at</Button>) },
      ]} />
      {list.data && (list.data.next || pages.previous) && <NewestFirst pages={pages} next={list.data.next} />}
      {!looked && now && <Look key={now.id} of={now} close={() => setAt(undefined)} done={() => { setAt(undefined); list.again(); done(); }} />}
    </>
  );
}

function Look({ of, close, done }: { of: Schemas['PhoneAlert']; close: () => void; done: () => void }) {
  const { f, set } = useForm({ note: '' }, look, of.id);
  const saving = useSaving(look, of.id);
  return (
    <Form title={`${alerts[of.kind]}, ${of.model}`} right={look} saving={saving} fields={['note']} onCancel={close} onSave={async () => {
      const body = { note: f.note.trim() };
      if (!body.note) return saving.miss('note');
      if (await saving.save({ id: of.id, ...body }, (header) => core.POST('/client-phones/alerts/{id}/look', { params: { path: { id: of.id }, header }, body }))) done();
    }}>
      <Fields><TextField label="What was found" wide required maxLength={300} value={f.note} onChange={(e) => set('note', e.target.value)} problem={saving.at('note')} hint="For example: called the client, who bought this phone from a brother" /></Fields>
    </Form>
  );
}

const some = { '': 'All', waiting: states.waiting[0], active: states.active[0], blocked: states.blocked[0], removed: states.removed[0], refused: states.refused[0], started: states.started[0] };
function All() {
  const [text, setText] = useState('');
  const [state, setState] = useState<Schemas['PhoneState'] | ''>('');
  const [office, setOffice] = useState<Choice>();
  const query = { search: useCalm(text) || undefined, state: state || undefined, office: office?.id, limit: 25 };
  const key = JSON.stringify(query);
  const pages = usePages(key);
  const list = useLoad(`${key}${pages.cursor}`, (signal) => core.GET('/client-phones', { params: { query: { ...query, cursor: pages.cursor } }, signal }));
  return (
    <>
      <Tools>
        <SearchBox label="Client, phone or last 4 of the number" value={text} onChange={setText} />
        <SelectField hideLabel label="Status" value={state} onChange={(e) => setState(e.target.value as typeof state)} options={options(some)} />
        <FindField hideLabel label="Office" placeholder="All offices" value={office} onChange={setOffice} find={findOffices} />
      </Tools>
      <Table label="Phones" rows={list.data?.items} rowKey={(r) => r.id} problem={list.problem?.text} empty="No phone fits this search." columns={[
        { name: 'Client', cell: (r) => <Link href={placeOfPhone(r.id)}>{r.client.name}</Link> },
        { name: 'Phone', cell: (r) => r.model },
        { name: 'Number', cell: (r) => <><Link href={`${phones}/${r.phone_id}`}><Number last4={r.last4} /></Link>{r.crowded && <> <Chip tone="wait">Many clients</Chip></>}</> },
        { name: 'Office', cell: (r) => r.office.name },
        { name: 'Last use', cell: (r) => fullTime(r.last_at) },
        { name: 'Status', cell: (r) => <PhoneState of={r} /> },
      ]} />
      {list.data && <NewestFirst pages={pages} next={list.data.next} />}
    </>
  );
}

function Rules() {
  const now = useLoad('phone rule', (signal) => core.GET('/client-phones/rule', { signal }));
  return <Loaded from={now}>{(r) => <Rule key={r.version} of={r} done={now.again} />}</Loaded>;
}

const systems: Record<Schemas['PhoneRule']['changed_system'], string> = { refuse: 'Refuse', lower: 'Lower the limits', alert: 'Only an alert' };
const apps: Record<Schemas['PhoneRule']['changed_app'], string> = { refuse: 'Refuse', alert: 'Only an alert' };
function Rule({ of, done }: { of: Schemas['PhoneRule']; done: () => void }) {
  const { f, set } = useForm({ clients: String(of.clients), branch_only: of.branch_only, day_most: of.day_most, lower_days: String(of.lower_days), changed_system: of.changed_system, changed_app: of.changed_app, oldest_app: of.oldest_app, keep_months: String(of.keep_months) }, rule);
  const saving = useSaving(rule);
  const number = (key: 'clients' | 'lower_days' | 'keep_months', label: string, hint?: string) => <TextField label={label} inputMode="numeric" required value={String(f[key])} onChange={(e) => set(key, e.target.value)} problem={saving.at(key)} hint={hint} />;
  return (
    <Form right={rule} saving={saving} fields={['clients', 'branch_only', 'day_most', 'lower_days', 'changed_system', 'changed_app', 'oldest_app', 'keep_months']} onSave={async () => {
      const whole = (text: string) => (/^\d+$/.test(text.trim()) ? parseInt(text, 10) : -1);
      const body = { version: of.version, clients: whole(f.clients), branch_only: f.branch_only, day_most: typed(f.day_most), lower_days: whole(f.lower_days), changed_system: f.changed_system, changed_app: f.changed_app, oldest_app: f.oldest_app.trim(), keep_months: whole(f.keep_months) };
      for (const key of ['clients', 'lower_days', 'keep_months'] as const) if (body[key] < 0) return saving.miss(key);
      if (await saving.save(body, (header) => core.PUT('/client-phones/rule', { params: { header }, body }))) done();
    }}>
      <Card title="Always so"><p>A client has one active phone. When a new phone is used, the old one is signed out. Only accounts of one person can be used in the app: joint accounts and accounts of companies cannot.</p></Card>
      <Fields>
        {number('clients', 'Clients on one phone', 'One more waits for a decision, and there is an alert')}
        <SelectField label="Proof of a new phone" value={f.branch_only ? 'branch' : 'any'} onChange={(e) => set('branch_only', e.target.value === 'branch')} options={[{ value: 'any', name: 'Old phone, or ID and face, or branch' }, { value: 'branch', name: 'Only at a branch' }]} problem={saving.at('branch_only')} />
        <TextField label={`Most in one day from a new phone${of.currency ? `, ${of.currency}` : ''}`} inputMode="decimal" required value={f.day_most} onChange={(e) => set('day_most', e.target.value)} problem={saving.at('day_most')} />
        {number('lower_days', 'For how many days', 'None with 0')}
        <SelectField label="Changed system" value={f.changed_system} onChange={(e) => set('changed_system', e.target.value as typeof f.changed_system)} options={options(systems)} problem={saving.at('changed_system')} hint="A phone that was opened up so that other programs can look into the app" />
        <SelectField label="Changed app" value={f.changed_app} onChange={(e) => set('changed_app', e.target.value as typeof f.changed_app)} options={options(apps)} problem={saving.at('changed_app')} hint="An app that is not the one of this institution" />
        <TextField label="Oldest version of the app" required maxLength={14} value={f.oldest_app} onChange={(e) => set('oldest_app', e.target.value)} problem={saving.at('oldest_app')} hint="Older ones are asked to update, for example 2.0" />
        {number('keep_months', 'Delete phones that are not used after', 'Months')}
      </Fields>
    </Form>
  );
}

/** What counts only in online banking. Everything else is the same as in the app. */
function OnlineRules() {
  const now = useLoad('online rule', (signal) => core.GET('/online-banking/rule', { signal }));
  return <Loaded from={now}>{(r) => <OnlineRule key={r.version} of={r} done={now.again} />}</Loaded>;
}
function OnlineRule({ of, done }: { of: Schemas['PayRule']; done: () => void }) {
  const { f, set } = useForm({ new_days: String(of.new_days), new_most: of.new_most }, online);
  const saving = useSaving(online);
  return (
    <Form right={online} saving={saving} fields={['new_days', 'new_most']} onSave={async () => {
      if (!/^\d+$/.test(f.new_days.trim())) return saving.miss('new_days');
      const body = { version: of.version, new_days: parseInt(f.new_days, 10), new_most: typed(f.new_most) };
      if (await saving.save(body, (header) => core.PUT('/online-banking/rule', { params: { header }, body }))) done();
    }}>
      <Card title="Always so"><p>Who signs in gives the password and a code from an authenticator app or an SMS. Each payment to somebody else needs a new code. Money between the own accounts and the payment of the own loan need none.</p></Card>
      <Fields>
        <TextField label="A receiver is new for how many days" inputMode="numeric" required value={f.new_days} onChange={(e) => set('new_days', e.target.value)} problem={saving.at('new_days')} hint="After the first payment in online banking. None with 0" />
        <TextField label={`Most that a new receiver gets in these days${of.currency ? `, ${of.currency}` : ''}`} inputMode="decimal" required value={f.new_most} onChange={(e) => set('new_most', e.target.value)} problem={saving.at('new_most')} hint="All payments to this receiver together" />
      </Fields>
      <p>The limit for a new phone counts for a new browser too, and the limits of the client count as everywhere. What clients find in online banking is set under Menus.</p>
    </Form>
  );
}
