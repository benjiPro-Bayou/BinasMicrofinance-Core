'use client';

import Link from 'next/link';
import { useEffect, useState } from 'react';
import { Button, Card, CheckField, Fields, FindField, Note, PageHead, SelectField, Table, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount } from '../amounts';
import { core } from '../core';
import { corrected } from '../correcting';
import { findOffices, findStaff, findUsers, useForm, useLoad, usePages, useSaving } from '../data';
import { AccountField, useChart, useCurrencies } from '../ledger';
import { newId } from '../new-id';
import { Form, fullTime, Loaded, NewestFirst } from '../parts';
import { Shown, useReports, type Report } from '../reports';
import { forms, State, weekdays, whenOf } from '../reports-kept';

type Schedule = Schemas['ReportSchedule'];
const right = 'reports.schedule.save';
const options = (names: Record<string, string>) => Object.entries(names).map(([value, name]) => ({ value, name }));

/** A report that was made before, as it was then. */
export function KeptReport({ id, home }: { id: string; home: string }) {
  const kept = useLoad(id, (signal) => core.GET('/kept-reports/{id}', { params: { path: { id } }, signal }));
  return (
    <>
      <PageHead title={kept.data?.name ?? 'Kept report'} crumb={<Link href={`${home}?tab=kept`}>Made for me</Link>} />
      <Loaded from={kept}>{(of) => <Shown of={of} />}</Loaded>
    </>
  );
}

export function NewSending({ home }: { home: string }) {
  const [id, setId] = useState(newId);
  return (
    <>
      <PageHead title="Send a report by time" crumb={<Link href={`${home}?tab=by-time`}>Sent by time</Link>} />
      <SendingForm key={id} id={id} done={() => setId(newId())} />
    </>
  );
}

export function OneSending({ id, home }: { id: string; home: string }) {
  const found = useLoad(id, (signal) => core.GET('/report-schedules/{id}', { params: { path: { id } }, signal }));
  return (
    <>
      <PageHead title={found.data?.report.name ?? 'Sent by time'} crumb={<Link href={`${home}?tab=by-time`}>Sent by time</Link>} />
      <Loaded from={found}>{(s) => (
        <div className="stack">
          <p className="soft">{whenOf(s)}.{s.next_at && ` Next ${fullTime(s.next_at)}.`}{s.for_office && ` Only for people of ${s.for_office.name} and the offices below it.`}</p>
          <SendingForm key={s.version} id={id} of={s} done={found.again} />
          <Sent id={id} />
        </div>
      )}</Loaded>
    </>
  );
}

function Sent({ id }: { id: string }) {
  const pages = usePages(id);
  const list = useLoad(`${id} ${pages.cursor}`, (signal) => core.GET('/report-schedules/{id}/sent', { params: { path: { id }, query: { limit: 20, cursor: pages.cursor } }, signal }));
  return (
    <Card title="Who got it">
      <Table label="Who got it" rows={list.data?.items} rowKey={(s) => s.id} problem={list.problem?.text} empty="It was not sent yet." columns={[
        { name: 'Person', cell: (s) => s.who },
        { name: 'Due', cell: (s) => fullTime(s.due_at) },
        { name: 'State', cell: (s) => <><State of={s.state} />{s.problem && s.state !== 'ready' && <span className="soft"> {s.problem}</span>}</> },
        { name: 'Tries', right: true, cell: (s) => s.tries },
        { name: 'Ready', cell: (s) => (s.ready_at ? fullTime(s.ready_at) : '') },
        { name: 'Rows', right: true, cell: (s) => (s.rows === undefined ? '' : amount(String(s.rows))) },
      ]} />
      {list.data && <NewestFirst pages={pages} next={list.data.next} />}
    </Card>
  );
}

function SendingForm(p: { id: string; of?: Schedule; done: () => void }) {
  const reports = useReports();
  const roles = useLoad('roles for reports', (signal) => core.GET('/report-schedules', { params: { query: { limit: 1 } }, signal }));
  return <Loaded from={reports}>{(list) => <Loaded from={roles}>{(r) => <Fill {...p} reports={list.items} currency={list.base_currency} roles={r.roles} />}</Loaded>}</Loaded>;
}

/** A corrected request holds only keys, so their names are read. */
function useNames(known: Record<string, string>, wanted: { offices: string[]; users: string[]; staff: string[] }) {
  const [names, setNames] = useState(known);
  useEffect(() => {
    const add = (id: string, name?: string) => { if (name) setNames((now) => ({ ...now, [id]: name })); };
    for (const id of wanted.offices.filter((x) => !known[x])) void core.GET('/offices/{id}', { params: { path: { id } } }).then(({ data }) => add(id, data?.name), () => undefined);
    for (const id of wanted.users.filter((x) => !known[x])) void core.GET('/users/{id}', { params: { path: { id } } }).then(({ data }) => add(id, data && `${data.first_name} ${data.last_name}`), () => undefined);
    for (const id of wanted.staff.filter((x) => !known[x])) void core.GET('/employees/{id}', { params: { path: { id } } }).then(({ data }) => add(id, data && `${data.first_name} ${data.last_name}`), () => undefined);
    // Only what the form opens with. Later choices bring their names along.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  return { names, add: (id: string, name: string) => setNames((now) => ({ ...now, [id]: name })) };
}

function Fill({ id, of, done, reports, currency, roles }: { id: string; of?: Schedule; done: () => void; reports: Report[]; currency: string; roles: Schemas['Named'][] }) {
  const { f, set, setForm } = useForm({
    report_id: of?.report.id ?? '', office_id: of?.office?.id, currency: of?.currency ?? currency, account_id: of?.account_id, staff_id: of?.staff?.id,
    every: of?.every ?? ('day' as const), weekday: of?.weekday ?? 1, month_day: of?.month_day ?? 1, at: of?.at ?? '07:00', form: of?.form ?? ('screen' as const), large: of?.large ?? false,
    people: of?.people.map((x) => x.id) ?? [], roles: of?.roles.map((x) => x.id) ?? [], status: of?.status ?? ('active' as const),
  }, right);
  // What was not chosen is not in the request, and must not come back from the saved one.
  const [office, setOffice] = useState(() => (corrected(right) ? corrected(right)!.content.office_id as string | undefined : f.office_id));
  const { names, add } = useNames(Object.fromEntries([of?.office, of?.staff, ...(of?.people ?? [])].filter((x) => x !== undefined).map((x) => [x.id, x.name])),
    { offices: office ? [office] : [], users: f.people, staff: f.staff_id ? [f.staff_id] : [] });
  const saving = useSaving(right);
  const { at } = saving;
  const chart = useChart();
  const currencies = useCurrencies();
  const report = reports.find((r) => r.id === f.report_id);
  const listed = of && !report ? [{ value: of.report.id, name: of.report.name }] : [];
  const money = currencies.items.some((c) => c.code === f.currency) ? currencies.items : [{ code: f.currency, name: '' }, ...currencies.items];
  const chosen = (key?: string) => (key ? { id: key, name: names[key] ?? 'Reading the name' } : undefined);
  return (
    <Form right={right} title={of ? 'Change the sending' : 'The sending'} saving={saving}
      fields={['report_id', 'choices.currency', 'choices.account_id', 'choices.staff_id', 'every', 'weekday', 'month_day', 'at', 'form', 'people', 'roles', 'status']} onSave={async () => {
        if (!f.report_id) return saving.miss('report_id');
        const body: Schemas['ReportScheduleInput'] = {
          version: of?.version ?? 0, report_id: f.report_id, office_id: office, every: f.every, at: f.at, form: f.form, large: f.large && f.form !== 'screen', people: f.people, roles: f.roles, status: f.status,
          ...(f.every === 'week' && { weekday: f.weekday }), ...(f.every === 'month' && { month_day: f.month_day }),
          ...(report?.by_currency && { currency: f.currency }), ...(report?.by_account && { account_id: f.account_id }), ...(report?.by_staff && { staff_id: f.staff_id }),
        };
        if (await saving.save({ id, ...body }, (header) => core.PUT('/report-schedules/{id}', { params: { path: { id }, header }, body }))) done();
      }}>
      <Fields>
        <SelectField label="Report" required value={f.report_id} onChange={(e) => set('report_id', e.target.value)} problem={at('report_id')}
          options={[{ value: '', name: 'Choose a report' }, ...listed, ...reports.map((r) => ({ value: r.id, name: r.name }))]} />
        <FindField label="Office" placeholder="The offices of each person" value={chosen(office)} onChange={(o) => { if (o) add(o.id, o.name); setOffice(o?.id); }} find={findOffices} />
        {report?.by_currency && <SelectField label="Currency" required value={f.currency} onChange={(e) => set('currency', e.target.value)} options={money.map((c) => ({ value: c.code, name: `${c.code} ${c.name}`.trim() }))} problem={at('choices.currency')} />}
        {report?.by_account && <AccountField label="Account" required accounts={(chart.data?.items ?? []).filter((a) => !a.header)} value={f.account_id} onChange={(v) => set('account_id', v)} problem={at('choices.account_id')} />}
        {report?.by_staff && <FindField label="Member of staff" required value={chosen(f.staff_id)} onChange={(s) => { if (s) add(s.id, s.name); set('staff_id', s?.id); }} find={findStaff} problem={at('choices.staff_id')} />}
        <SelectField label="How often" required value={f.every} onChange={(e) => set('every', e.target.value as Schedule['every'])} options={options({ day: 'Every day', week: 'Every week', month: 'Every month' })} problem={at('every')} />
        {f.every === 'week' && <SelectField label="Day of the week" required value={String(f.weekday)} onChange={(e) => set('weekday', Number(e.target.value))} options={weekdays.map((name, n) => ({ value: String(n + 1), name }))} problem={at('weekday')} />}
        {f.every === 'month' && <SelectField label="Day of the month" required value={String(f.month_day)} onChange={(e) => set('month_day', Number(e.target.value))} options={Array.from({ length: 31 }, (_, n) => ({ value: String(n + 1), name: n === 30 ? 'The last day' : String(n + 1) }))} problem={at('month_day')} />}
        <TextField label="Hour" type="time" required value={f.at} onChange={(e) => set('at', e.target.value)} hint="The clock of the institution" problem={at('at')} />
        <SelectField label="As" required value={f.form} onChange={(e) => set('form', e.target.value as Schedule['form'])} options={options(forms)} hint="Who may not take files out reads it in the portal" problem={at('form')} />
        {of && <SelectField label="Status" value={f.status} onChange={(e) => set('status', e.target.value as Schedule['status'])} options={options({ active: 'Active', off: 'Off' })} problem={at('status')} />}
      </Fields>
      {report && report.dates !== 'none' && <p className="soft">It is about {f.every === 'day' ? 'the day before' : f.every === 'week' ? 'the seven days before' : 'the last whole month'}{report.dates === 'day' && f.every !== 'day' ? ', as it stood on the last of these days' : ''}. It waits until that day is closed.</p>}
      {f.form !== 'screen' && <div className="choices"><CheckField label="The file may have more than 20,000 rows" checked={f.large} onChange={(e) => set('large', e.target.checked)} /></div>}
      <fieldset>
        <legend className="label">Sent to everybody with these roles</legend>
        <div className="choices">{roles.map((r) => <CheckField key={r.id} label={r.name} checked={f.roles.includes(r.id)} onChange={(e) => set('roles', e.target.checked ? [...f.roles, r.id] : f.roles.filter((x) => x !== r.id))} />)}</div>
        {at('roles') && <Note tone="bad">{at('roles')}</Note>}
      </fieldset>
      <FindField label="And to these people" placeholder="Type a name" value={undefined} find={findUsers} problem={at('people')}
        onChange={(u) => { if (!u) return; add(u.id, u.name); setForm((now) => (now.people.includes(u.id) ? now : { ...now, people: [...now.people, u.id] })); }} />
      {f.people.length > 0 && <ul className="file-list">{f.people.map((u) => (
        <li key={u}><span>{names[u] ?? 'Reading the name'}</span><Button aria-label={`Remove ${names[u] ?? ''}`} onClick={() => set('people', f.people.filter((x) => x !== u))}>Remove</Button></li>
      ))}</ul>}
    </Form>
  );
}
