'use client';

import { useState, type ReactNode } from 'react';
import { Button, CheckField, Fields, Figures, FindField, Note, Pills, SelectField, Table, TextField, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount, typed } from '../amounts';
import { FilesField, type FileFacts, type From } from '../clients/files';
import { clientsOf, findClients, officeOf } from '../clients/find';
import { core } from '../core';
import { corrected } from '../correcting';
import { findOffices, useForm, useLoad, useSaving } from '../data';
import { CurrencyField, useCurrencies } from '../ledger';
import { Can, useRights } from '../me';
import { newId } from '../new-id';
import { Form, fullDay, Loaded } from '../parts';
import { problemOf } from '../problems';
import { channels, exceptionReasons, fromField, hours, kinds, options, reasons, specialReasons, toField, type Limit } from './words';

type Channel = Schemas['PayChannel'];
type AmountName = 'each' | 'client_day' | 'office_day';
const maybe = (text: string) => typed(text) || undefined;

/** The amounts of the National Bank and the currency of the institution. */
export const useNational = () => useLoad('national limits', (signal) => core.GET('/national-limits', { signal }));

/** The names of the client levels, for those who may read the rules for clients. */
export function useClientLevels() {
  const may = useRights().sees('clients.rule.view');
  const { data } = useLoad<Schemas['ClientRules']>(`client levels ${may}`, async (signal) => (may ? core.GET('/client-rules', { signal }) : {}));
  return data?.levels.map((l) => l.name) ?? [];
}

/** Several offices or clients, each found by its name. */
export function Several({ label, find, value, onChange, problem, hint, more }: {
  label: string; find: (text: string, signal: AbortSignal) => Promise<Choice[]>; value: Choice[]; onChange: (value: Choice[]) => void; problem?: string; hint?: string;
  /** What else belongs to each of them. */
  more?: (one: Choice, n: number) => ReactNode;
}) {
  return (
    <div className="stack">
      <Fields><FindField label={label} required={!more} value={undefined} onChange={(c) => { if (c && !value.some((v) => v.id === c.id)) onChange([...value, c]); }} find={find} problem={problem} hint={hint} /></Fields>
      {value.length > 0 && (
        <ul className="file-list" aria-label={`${label}: chosen`}>{value.map((v, n) => (
          <li key={v.id}><span>{v.name}</span>{v.note && <span className="soft">{v.note}</span>}{more?.(v, n)}<Button aria-label={`Remove ${v.name}`} onClick={() => onChange(value.filter((x) => x.id !== v.id))}>Remove</Button></li>
        ))}</ul>
      )}
    </div>
  );
}

/** All channels, or some of them. */
export function ChannelsField({ value, onChange }: { value?: Channel[]; onChange: (value?: Channel[]) => void }) {
  const now = value ?? [];
  return (
    <fieldset className="choose">
      <legend>Channels</legend>
      <CheckField label="All channels, also new ones" checked={!value} onChange={(e) => onChange(e.target.checked ? undefined : ['teller'])} />
      {value && (Object.entries(channels) as [Channel, [string, boolean]][]).map(([key, [name, works]]) => (
        <CheckField key={key} label={works ? name : `${name}, not in use yet`} checked={now.includes(key)} disabled={now.length === 1 && now[0] === key} onChange={(e) => onChange(e.target.checked ? [...now, key] : now.filter((c) => c !== key))} />
      ))}
    </fieldset>
  );
}

const right = 'limits.limit.save';

/** Looks up what a request that was sent back names only by its key. */
export function OfficeLimitForm(props: { branch?: Choice; instead?: Limit; close?: () => void; done: () => void }) {
  const sent = corrected(right)?.content as Partial<Schemas['OfficeLimitInput']> | undefined;
  const ids = sent?.offices ?? [];
  const first = useLoad(`offices ${ids.join()}`, async () => ({ data: (await Promise.all(ids.map(officeOf))).filter((o) => o !== undefined) }));
  return <Loaded from={first}>{(offices) => <LimitFields {...props} first={offices} />}</Loaded>;
}

function LimitFields({ branch, instead, first, close, done }: { branch?: Choice; instead?: Limit; first: Choice[]; close?: () => void; done: () => void }) {
  const sent = corrected(right)?.content as Partial<Schemas['OfficeLimitInput']> | undefined;
  const base = useNational().data?.currency;
  const currencies = useCurrencies();
  const [id] = useState(newId);
  const [offices, setOffices] = useState<Choice[]>(first.length ? first : instead?.offices ?? (branch ? [branch] : []));
  const { f, set } = useForm({
    kind: (instead?.kind ?? 'cash_at') as Schemas['LimitKind'], currency: instead?.currency ?? '', each: instead?.each ?? '', client_day: instead?.client_day ?? '', office_day: instead?.office_day ?? '',
    transfers: instead?.transfers ?? false, hours: (instead?.hours ?? 'all') as Schemas['LimitHours'], temporary: instead?.temporary ?? branch !== undefined, reason: (instead?.reason ?? 'little_cash') as Schemas['LimitReason'],
    note: instead?.note ?? '', starts_now: true, review_on: '', tell_clients: false, tell_branch: true,
  }, right);
  const [some, setSome] = useState<Channel[] | undefined>(sent ? sent.channels : instead?.channels);
  const [starts, setStarts] = useState(toField(sent?.starts_at));
  const [ends, setEnds] = useState(toField(sent?.ends_at ?? instead?.ends_at));
  const saving = useSaving();
  const { at } = saving;
  const currency = f.currency || base || '';
  const replaces = instead?.id ?? sent?.replaces_id;
  const body: Schemas['OfficeLimitInput'] = {
    offices: offices.map((o) => o.id), kind: f.kind, currency, each: maybe(f.each), client_day: maybe(f.client_day), office_day: maybe(f.office_day), transfers: f.kind === 'clients_of' && f.transfers, channels: some, hours: f.hours,
    temporary: f.temporary, reason: f.reason, note: f.note.trim() || undefined, starts_now: f.starts_now, starts_at: f.starts_now ? undefined : fromField(starts), ends_at: f.temporary ? fromField(ends) : undefined,
    review_on: f.temporary ? undefined : f.review_on || undefined, replaces_id: replaces, tell_clients: f.tell_clients, tell_branch: f.tell_branch,
  };
  const key = JSON.stringify(body);
  const [asked, setAsked] = useState<{ key: string; data?: Schemas['OfficeLimitChecked']; problem?: string }>();
  const now = asked?.key === key ? asked : undefined;
  const compare = async () => {
    let got: { data?: Schemas['OfficeLimitChecked']; error?: unknown };
    try { got = await core.POST('/office-limits/check', { body }); } catch { got = { error: {} }; }
    setAsked({ key, data: got.data, problem: got.error === undefined ? undefined : problemOf(got.error).text });
  };
  const sum = (name: AmountName, label: string, hint?: string) => <TextField label={label} inputMode="decimal" autoComplete="off" value={f[name]} onChange={(e) => set(name, e.target.value)} problem={at(name)} hint={hint} />;
  return (
    <Form title={instead ? 'A new limit in its place' : branch ? `A stricter limit for ${branch.name}` : 'New limit'} right={right} saving={saving} onCancel={close}
      fields={['offices', 'currency', 'each', 'client_day', 'office_day', 'transfers', 'note', 'starts_at', 'ends_at', 'review_on']} onSave={async () => { if (await saving.save({ id, ...body }, (header) => core.PUT('/office-limits/{id}', { params: { path: { id }, header }, body }))) done(); }}>
      {branch ? <Note>A branch can only be stricter than its district. Somebody at the district or at head office agrees.</Note>
        : <Several label="Offices" value={offices} onChange={setOffices} find={findOffices} problem={at('offices')} hint="A district stands for each branch below it, one by one" />}
      <Fields>
        <SelectField label="Kind" required value={f.kind} disabled={!!replaces} onChange={(e) => set('kind', e.target.value as typeof f.kind)} options={options(kinds)} hint={kinds[f.kind][1]} />
        {currencies.items.length > 1 && !branch && <CurrencyField of={currencies} value={currency} onChange={(v) => set('currency', v)} problem={at('currency')} />}
        {sum('each', `One payment in ${currency}`, 'An empty amount is no limit')}
        {sum('client_day', `One client, one day in ${currency}`)}
        {sum('office_day', `Whole branch, one day in ${currency}`)}
      </Fields>
      {f.kind === 'clients_of' && <CheckField label="Transfers to others and bills count too, not only cash" checked={f.transfers} onChange={(e) => set('transfers', e.target.checked)} />}
      <ChannelsField value={some} onChange={setSome} />
      <Fields>
        <SelectField label="Hours" value={f.hours} onChange={(e) => set('hours', e.target.value as typeof f.hours)} options={options(hours)} />
        <SelectField label="Reason" required value={f.reason} onChange={(e) => set('reason', e.target.value as typeof f.reason)} options={options(reasons)} />
        <TextField label="Why" maxLength={500} value={f.note} onChange={(e) => set('note', e.target.value)} problem={at('note')} hint="Only staff read it" />
      </Fields>
      {!replaces && <Pills label="How long" value={f.temporary ? 'time' : 'stays'} onChange={(v) => set('temporary', v === 'time')} options={[{ value: 'time', name: 'Temporary' }, { value: 'stays', name: 'Standing' }]} />}
      <CheckField label="Starts right after the approval" checked={f.starts_now} onChange={(e) => set('starts_now', e.target.checked)} />
      <Fields>
        {!f.starts_now && <TextField label="Starts" required type="datetime-local" value={starts} onChange={(e) => setStarts(e.target.value)} problem={at('starts_at')} />}
        {f.temporary ? <TextField label="Ends" required type="datetime-local" value={ends} onChange={(e) => setEnds(e.target.value)} problem={at('ends_at')} hint="Then the standing limit counts again" />
          : <TextField label="Look at it again on" required type="date" value={f.review_on} onChange={(e) => set('review_on', e.target.value)} problem={at('review_on')} />}
      </Fields>
      <CheckField label="Tell the branch" checked={f.tell_branch} onChange={(e) => set('tell_branch', e.target.checked)} />
      <CheckField label="Tell the clients of the branch" checked={f.tell_clients} onChange={(e) => set('tell_clients', e.target.checked)} />
      <div className="row"><Button disabled={!offices.length} onClick={() => void compare()}>What would it have stopped?</Button></div>
      {now?.problem && <Note tone="bad">{now.problem}</Note>}
      {now?.data && <Compared of={now.data} now={f} />}
    </Form>
  );
}

const spans: [AmountName, string][] = [['each', 'One payment'], ['client_day', 'One client, one day'], ['office_day', 'Whole branch, one day']];
const Compared = ({ of, now }: { of: Schemas['OfficeLimitChecked']; now: Record<AmountName, string> }) => (
  <section className="stack" aria-label="What it would have stopped">
    <Figures items={[
      { name: 'Payments above it', value: String(of.withdrawals), note: 'In the last seven days' }, { name: 'Clients', value: String(of.clients), note: 'Who made them' },
      { name: 'Standing instructions', value: String(of.standing), note: 'Would fail' }, { name: 'Branches', value: String(of.branches), note: 'It counts for each one' },
    ]} />
    {of.above.length > 0 && (
      <Table label="Next to the limits above" rows={spans} rowKey={([name]) => name} columns={[
        { name: 'What', cell: ([, text]) => text }, ...of.above.map((a) => ({ name: `${a.office}${a.temporary ? ', temporary' : ''}`, right: true, cell: ([name]: (typeof spans)[number]) => (a[name] ? amount(a[name]) : 'No limit') })),
        { name: 'New', right: true, cell: ([name]) => (now[name] ? amount(typed(now[name])) : 'No limit') },
      ]} />
    )}
  </section>
);

/** What a corrected request had: its files are read from the request until the new one is sent. */
export function useFiles(action: string) {
  const back = corrected(action);
  const [files, setFiles] = useState<FileFacts[]>(back?.files ?? []);
  const place = (f: FileFacts): From => (back?.files.some((x) => x.id === f.id) ? { request: back.id } : 'own');
  return { files, setFiles, place };
}

/** Finds the client of a request that was sent back first. */
function WithClient({ action, client, children }: { action: string; client?: Choice; children: (client?: Choice) => ReactNode }) {
  const id = client ? undefined : corrected(action)?.content.client_id as string | undefined;
  const first = useLoad(`client ${id}`, async () => ({ data: await clientsOf(id ? [id] : []) }));
  return client ? children(client) : <Loaded from={first}>{([found]) => children(found)}</Loaded>;
}

type Asks = { client?: Choice; close?: () => void; done: () => void };
export const SpecialForm = (p: Asks) => <WithClient action="limits.special.save" client={p.client}>{(first) => <SpecialFields {...p} first={first} />}</WithClient>;
export const ExceptionForm = (p: Asks) => <WithClient action="limits.exception.save" client={p.client}>{(first) => <ExceptionFields {...p} first={first} />}</WithClient>;

function SpecialFields({ client: fixed, first, close, done }: Asks & { first?: Choice }) {
  const action = 'limits.special.save';
  const [id] = useState(newId);
  const [client, setClient] = useState(first);
  const { f, set } = useForm({ reason: 'tax_payer' as Schemas['SpecialReason'], permit_number: '', permit_on: '', last_on: '', day: '', month: '', note: '' }, action);
  const [some, setSome] = useState((corrected(action)?.content as Partial<Schemas['SpecialLimitInput']> | undefined)?.channels);
  const { files, setFiles, place } = useFiles(action);
  const currency = useNational().data?.currency;
  const saving = useSaving();
  const { at } = saving;
  return (
    <Form title="Ask for a special limit" right={action} saving={saving} onCancel={close} fields={['client_id', 'permit_number', 'permit_on', 'last_on', 'day', 'month', 'note', 'files', 'files.']} onSave={async () => {
      if (!client) { saving.miss('client_id'); return; }
      const body = { client_id: client.id, reason: f.reason, permit_number: f.permit_number, permit_on: f.permit_on, last_on: f.last_on, day: typed(f.day), month: typed(f.month), channels: some, note: f.note.trim() || undefined, files: files.map((x) => x.id) };
      if (await saving.save({ id, ...body }, (header) => core.PUT('/special-limits/{id}', { params: { path: { id }, header }, body }))) done();
    }}>
      <Note>Only for a client with a permit of the National Bank, such as a high tax payer. It counts for cash and takes the place of the usual limits. A block, a temporary limit and the cash of the branch still count. Head office decides.</Note>
      <Fields>
        {!fixed && <FindField label="Client" required value={client} onChange={setClient} find={findClients()} problem={at('client_id')} placeholder="Name, number or phone" />}
        <SelectField label="Why" required value={f.reason} onChange={(e) => set('reason', e.target.value as typeof f.reason)} options={options(specialReasons)} />
        <TextField label="Number of the permit" required maxLength={60} value={f.permit_number} onChange={(e) => set('permit_number', e.target.value)} problem={at('permit_number')} />
        <TextField label="Permit from" required type="date" value={f.permit_on} onChange={(e) => set('permit_on', e.target.value)} problem={at('permit_on')} />
        <TextField label="Last day of the permit" required type="date" value={f.last_on} onChange={(e) => set('last_on', e.target.value)} problem={at('last_on')} hint="The special limit ends with it" />
        <TextField label={`One day${currency ? ` in ${currency}` : ''}`} required inputMode="decimal" autoComplete="off" value={f.day} onChange={(e) => set('day', e.target.value)} problem={at('day')} hint="As the permit says, or less" />
        <TextField label={`One month${currency ? ` in ${currency}` : ''}`} required inputMode="decimal" autoComplete="off" value={f.month} onChange={(e) => set('month', e.target.value)} problem={at('month')} />
        <TextField label="Note" maxLength={500} value={f.note} onChange={(e) => set('note', e.target.value)} problem={at('note')} />
      </Fields>
      <ChannelsField value={some} onChange={setSome} />
      <Fields><FilesField label="The scanned permit and other papers" required place={place} value={files} onChange={setFiles} problem={saving.within('files')} hint="The permit first. Pictures or PDF, up to 10 MB each" /></Fields>
    </Form>
  );
}

function ExceptionFields({ client: fixed, first, close, done }: Asks & { first?: Choice }) {
  const action = 'limits.exception.save';
  const [id] = useState(newId);
  const [client, setClient] = useState(first);
  const { f, set } = useForm({ amount: '', on: '', reason: 'hospital' as Schemas['ExceptionReason'], note: '' }, action);
  const { files, setFiles, place } = useFiles(action);
  const national = useNational().data;
  const currency = national?.currency;
  const most = national?.items.find((n) => n.counts);
  const saving = useSaving();
  const { at } = saving;
  return (
    <Form title="Ask for an exception" right={action} saving={saving} wrong={!currency} onCancel={close} fields={['client_id', 'amount', 'on', 'note', 'files', 'files.']} onSave={async () => {
      if (!client) { saving.miss('client_id'); return; }
      const body = { client_id: client.id, currency: currency!, amount: typed(f.amount), on: f.on, reason: f.reason, note: f.note.trim() || undefined, files: files.map((x) => x.id) };
      if (await saving.save({ id, ...body }, (header) => core.PUT('/limit-exceptions/{id}', { params: { path: { id }, header }, body }))) done();
    }}>
      <Note>One payment above the limit of the branch, the district or the client level, once, on one day. Head office or the district decides.{most && ` The National Bank allows a person ${amount(most.person_day)} in cash in a day; more needs a special limit.`}</Note>
      <Fields>
        {!fixed && <FindField label="Client" required value={client} onChange={setClient} find={findClients()} problem={at('client_id')} placeholder="Name, number or phone" />}
        <TextField label={`Amount${currency ? ` in ${currency}` : ''}`} required inputMode="decimal" autoComplete="off" value={f.amount} onChange={(e) => set('amount', e.target.value)} problem={at('amount')} />
        <TextField label="On" required type="date" value={f.on} onChange={(e) => set('on', e.target.value)} problem={at('on')} hint="Today or in the next 30 days" />
        <SelectField label="Reason" required value={f.reason} onChange={(e) => set('reason', e.target.value as typeof f.reason)} options={options(exceptionReasons)} />
        <TextField label="Note" maxLength={500} value={f.note} onChange={(e) => set('note', e.target.value)} problem={at('note')} />
      </Fields>
      <Fields><FilesField label="Paper" place={place} value={files} onChange={setFiles} problem={saving.within('files')} hint="Such as the bill. Pictures or PDF, up to 10 MB each" /></Fields>
    </Form>
  );
}

/** The amounts of the National Bank. New ones start on a day, and the old ones stay to read. */
export function National() {
  const action = 'limits.national.save';
  const list = useNational();
  const [fresh, setFresh] = useState(() => corrected(action) !== undefined);
  return (
    <Loaded from={list}>{({ items, currency }) => {
      const now = items.find((n) => n.counts);
      return (
        <>
          {!now && <Note tone="wait">No amounts are set, so only the limits of offices and client levels count.</Note>}
          <Table label="Limits of the National Bank" rows={items} rowKey={(n) => n.id} empty="Nobody entered the amounts yet." columns={[
            { name: 'From', cell: (n) => <>{fullDay(n.starts_on)}{n.counts && <span className="soft">, counts now</span>}</> }, { name: 'Person, one day', right: true, cell: (n) => amount(n.person_day) }, { name: 'Person, one month', right: true, cell: (n) => amount(n.person_month) },
            { name: 'Company, one day', right: true, cell: (n) => amount(n.company_day) }, { name: 'Company, one month', right: true, cell: (n) => amount(n.company_month) }, { name: 'Directive', cell: (n) => n.directive }, { name: 'Approved by', cell: (n) => n.made.approved_by.join(', ') },
          ]} />
          <Note>All cash of a client counts together, in every branch, in {currency}. Nobody gets more in cash than this, except with a special limit.</Note>
          <Table label="Which limit wins" rows={[['1', 'A block or a stop, always first'], ['2', 'The special limit of the client, for cash'], ['3', 'The smallest of all others']]} rowKey={([n]) => n!} columns={[{ name: 'Order', cell: ([n]) => n }, { name: 'What decides', cell: ([, text]) => text }]} />
          {fresh ? <NationalForm key={items.length} now={now} currency={currency} close={() => setFresh(false)} done={() => { setFresh(false); list.again(); }} /> : <Can make={action}><div className="row"><Button onClick={() => setFresh(true)}>Enter new amounts</Button></div></Can>}
        </>
      );
    }}</Loaded>
  );
}

function NationalForm({ now, currency, close, done }: { now?: Schemas['NationalLimit']; currency: string; close: () => void; done: () => void }) {
  const action = 'limits.national.save';
  const [id] = useState(newId);
  const { f, set } = useForm({ person_day: now?.person_day ?? '', person_month: now?.person_month ?? '', company_day: now?.company_day ?? '', company_month: now?.company_month ?? '', directive: now?.directive ?? '', starts_on: '' }, action);
  const { files, setFiles, place } = useFiles(action);
  const saving = useSaving();
  const { at } = saving;
  const sum = (name: 'person_day' | 'person_month' | 'company_day' | 'company_month', label: string) => <TextField label={`${label} in ${currency}`} required inputMode="decimal" autoComplete="off" value={f[name]} onChange={(e) => set(name, e.target.value)} problem={at(name)} />;
  return (
    <Form title="New amounts of the National Bank" right={action} saving={saving} onCancel={close} fields={['person_day', 'person_month', 'company_day', 'company_month', 'directive', 'starts_on', 'files', 'files.']} onSave={async () => {
      const body = { person_day: typed(f.person_day), person_month: typed(f.person_month), company_day: typed(f.company_day), company_month: typed(f.company_month), directive: f.directive, starts_on: f.starts_on, files: files.map((x) => x.id) };
      if (await saving.save({ id, ...body }, (header) => core.PUT('/national-limits/{id}', { params: { path: { id }, header }, body }))) done();
    }}>
      <Fields>
        {sum('person_day', 'Person, one day')}{sum('person_month', 'Person, one month')}{sum('company_day', 'Company, one day')}{sum('company_month', 'Company, one month')}
        <TextField label="Directive" required maxLength={60} value={f.directive} onChange={(e) => set('directive', e.target.value)} problem={at('directive')} />
        <TextField label="Works from" required type="date" value={f.starts_on} onChange={(e) => set('starts_on', e.target.value)} problem={at('starts_on')} />
      </Fields>
      <Fields><FilesField label="Letter or directive" place={place} value={files} onChange={setFiles} problem={saving.within('files')} /></Fields>
    </Form>
  );
}
