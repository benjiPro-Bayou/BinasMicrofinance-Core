'use client';

import Link from 'next/link';
import { useState, type ReactNode } from 'react';
import { Button, Chip, Details, Fields, FindField, Note, Pills, SearchBox, Table, TextField, Tools, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount } from '../amounts';
import { FileList } from '../clients/files';
import { placeOfClient } from '../clients/find';
import { core } from '../core';
import { findOffices, useCalm, useForm, useFresh, useLoad, usePages, useSaving } from '../data';
import { useRights } from '../me';
import { Form, fullDay, fullTime, NewestFirst } from '../parts';
import { PortalLink } from '../portal';
import { channelsOf, channels, exceptionReasons, exceptionStates, hours, kinds, options, placesOf, reasons, specialReasons, states, levels, whoOf, type Block, type Exception, type Limit, type Special, type State } from './words';

const money = (text?: string) => (text ? amount(text) : 'No limit');
const pickedStates = options(states);

export const StateChip = ({ of }: { of: State }) => <Chip tone={states[of][1]}>{states[of][0]}</Chip>;

/** Who asked for something and who agreed. */
export const madeBy = (made: Schemas['LimitMade']): [string, ReactNode][] => [['Asked by', made.asked_by], ['Approved by', made.approved_by.join(', ') || 'Nobody yet']];

/** The office above a list. Without it all offices of this person count. */
function OfficeTool({ value, onChange }: { value?: Choice; onChange: (office?: Choice) => void }) {
  return <FindField label="Office" hideLabel value={value} onChange={onChange} find={findOffices} placeholder="All offices" />;
}

const until = (l: Limit) => (l.temporary ? `Temporary, until ${fullTime(l.ends_at!)}` : `Standing${l.review_on ? `, look again on ${fullDay(l.review_on)}` : ''}`);

/** Limits of offices. With a branch, those that count for it, also from its district. */
export function OfficeLimits({ branch, open }: { branch?: string; open?: (l: Limit) => string }) {
  const [office, setOffice] = useState<Choice>();
  const [state, setState] = useState<State>('active');
  const below = branch ?? office?.id;
  const key = `limits ${below} ${state}`;
  const pages = usePages(key);
  const list = useLoad(`${key} ${pages.cursor}`, (signal) => core.GET('/office-limits', { params: { query: { below, state, cursor: pages.cursor, limit: 25 } }, signal }));
  useFresh(list.again);
  return (
    <>
      <Tools>
        {!branch && <OfficeTool value={office} onChange={setOffice} />}
        <Pills label="Which limits" value={state} onChange={setState} options={pickedStates} />
      </Tools>
      <Table label="Limits of offices" rows={list.data?.items} rowKey={(l) => l.id} problem={list.problem?.text} empty={state === 'active' ? 'No office has an own limit now. The limits of the National Bank and of the client levels always count.' : 'Nothing here.'} columns={[
        { name: 'Office', cell: (l) => (open ? <Link href={open(l)}>{placesOf(l.offices)}</Link> : placesOf(l.offices)) }, { name: 'Kind', cell: (l) => kinds[l.kind][0] },
        { name: 'One payment', right: true, cell: (l) => money(l.each) }, { name: 'One client, one day', right: true, cell: (l) => money(l.client_day) }, { name: 'Whole branch, one day', right: true, cell: (l) => money(l.office_day) },
        { name: 'Type', cell: (l) => (state === 'waiting' ? `From ${fullTime(l.starts_at)}. ${until(l)}` : state === 'ended' && l.ends_at ? `Ended ${fullTime(l.ends_at)}` : until(l)) }, { name: 'Stopped', right: true, cell: (l) => l.stopped },
      ]} />
      {list.data && <NewestFirst pages={pages} next={list.data.next} />}
    </>
  );
}

export const LimitDetails = ({ of: l }: { of: Limit }) => (
  <Details items={[
    ['Offices', placesOf(l.offices, 20)], ['Kind', kinds[l.kind][0]], ['Currency', l.currency], ['One payment', money(l.each)], ['One client, one day', money(l.client_day)], ['Whole branch, one day', money(l.office_day)],
    ['Counts', l.transfers ? 'Cash and transfers to others' : 'Cash only'], ['Channels', channelsOf(l.channels)], ['Hours', hours[l.hours]], ['Type', until(l)], ['Reason', reasons[l.reason]], ...(l.note ? [['Note', l.note] as [string, string]] : []),
    ['Starts', fullTime(l.starts_at)], ...(l.ends_at ? [['Ends', fullTime(l.ends_at)] as [string, string]] : []), ...(l.end_reason ? [['Why it ended', l.end_reason] as [string, string]] : []), ...madeBy(l.made),
  ]} />
);

/** Special limits with a permit of the National Bank. */
export function SpecialLimits({ client, branch }: { client?: string; branch?: string }) {
  const { makes } = useRights();
  const [office, setOffice] = useState<Choice>();
  const [text, setText] = useState('');
  const [state, setState] = useState<State>('active');
  const [shown, setShown] = useState<string>();
  const [stops, setStops] = useState<Special>();
  const search = useCalm(text);
  const below = branch ?? office?.id;
  const key = client ? `special ${client}` : `special ${below} ${state} ${search}`;
  const pages = usePages(key);
  const list = useLoad(`${key} ${pages.cursor}`, (signal) => core.GET('/special-limits', { params: { query: client ? { client, cursor: pages.cursor, limit: 25 } : { below, state, search: search || undefined, cursor: pages.cursor, limit: 25 } }, signal }));
  useFresh(list.again);
  const one = list.data?.items.find((s) => s.id === shown);
  return (
    <>
      {!client && (
        <Tools>
          <SearchBox label="Client or number" value={text} onChange={setText} />
          {!branch && <OfficeTool value={office} onChange={setOffice} />}
          <Pills label="Which special limits" value={state} onChange={setState} options={pickedStates} />
        </Tools>
      )}
      {stops && <StopSpecial key={stops.id} of={stops} close={() => setStops(undefined)} done={() => { setStops(undefined); list.again(); }} />}
      <Table label="Special limits" rows={list.data?.items} rowKey={(s) => s.id} problem={list.problem?.text} empty={client ? 'This client has no special limit.' : 'No client has a special limit here.'} columns={[
        { name: 'Client', cell: (s) => <Who of={s.client} plain={client !== undefined} /> }, { name: 'Permit', cell: (s) => s.permit_number },
        { name: 'One day', right: true, cell: (s) => amount(s.day) }, { name: 'One month', right: true, cell: (s) => amount(s.month) }, { name: 'Works until', cell: (s) => fullDay(s.last_on) },
        { name: 'Status', cell: (s) => <>{s.stopped_at ? <Chip tone="bad">Stopped</Chip> : <StateChip of={s.state} />}{s.stop_reason && <span className="soft"> {s.stop_reason}</span>}</> },
        { name: '', cell: (s) => <div className="row"><Button aria-label={`Show the special limit of ${s.client.name}, ${s.permit_number}`} onClick={() => setShown(shown === s.id ? undefined : s.id)}>{shown === s.id ? 'Hide' : 'Show'}</Button>
          {s.state !== 'ended' && makes('limits.special.stop') && <Button look="danger" aria-label={`Stop the special limit of ${s.client.name}, ${s.permit_number}`} onClick={() => setStops(s)}>Stop</Button>}</div> },
      ]} />
      {list.data && (!client || pages.previous || list.data.next) && <NewestFirst pages={pages} next={list.data.next} />}
      {one && (
        <section className="stack" aria-label={`Special limit of ${one.client.name}`}>
          <Details items={[
            ['Client', one.client.name], ['Why', specialReasons[one.reason]], ['Permit', `${one.permit_number}, ${fullDay(one.permit_on)}`], ['Works', `${fullDay(one.starts_at.slice(0, 10))} to ${fullDay(one.last_on)}`], ['One day', `${one.currency} ${amount(one.day)}`],
            ['One month', `${one.currency} ${amount(one.month)}`], ['Channels', channelsOf(one.channels)], ...(one.note ? [['Note', one.note] as [string, string]] : []), ...madeBy(one.made), ...(one.stopped ? [['Stopped by', one.stopped.asked_by] as [string, string]] : []),
          ]} />
          <FileList from={{ special: one.id }} files={one.files} />
        </section>
      )}
    </>
  );
}

const Who = ({ of, plain }: { of: Schemas['AccountClientShort']; plain?: boolean }) => (plain ? of.name : <><PortalLink href={placeOfClient(of)}>{of.name}</PortalLink><br /><span className="soft num">{of.number}</span></>);

/** Done at once by one person at head office. A second one looks at it afterwards. */
function StopSpecial({ of, close, done }: { of: Special; close: () => void; done: () => void }) {
  const right = 'limits.special.stop';
  const { f, set } = useForm({ reason: '' }, right, of.id);
  const saving = useSaving();
  return (
    <Form title={`Stop the special limit of ${of.client.name}`} right={right} atOnce action="Stop it now" saving={saving} fields={['reason']} onCancel={close} onSave={async () => {
      const body = { version: of.version, reason: f.reason };
      if (await saving.save({ stop: of.id, ...body }, (header) => core.PUT('/special-limits/{id}/stop', { params: { path: { id: of.id }, header }, body }))) done();
    }}>
      <Note tone="wait">It stops at once, and the usual limits count for this client again. Somebody else says afterwards whether that was right.</Note>
      <Fields><TextField label="Reason" required maxLength={300} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={saving.at('reason')} /></Fields>
    </Form>
  );
}

/** Payments that may go above a limit once, on one day. */
export function Exceptions({ client, branch }: { client?: string; branch?: string }) {
  const [office, setOffice] = useState<Choice>();
  const [text, setText] = useState('');
  const [shown, setShown] = useState<string>();
  const search = useCalm(text);
  const below = branch ?? office?.id;
  const key = client ? `exceptions ${client}` : `exceptions ${below} ${search}`;
  const pages = usePages(key);
  const list = useLoad(`${key} ${pages.cursor}`, (signal) => core.GET('/limit-exceptions', { params: { query: client ? { client, cursor: pages.cursor, limit: 25 } : { below, search: search || undefined, cursor: pages.cursor, limit: 25 } }, signal }));
  useFresh(list.again);
  const one = list.data?.items.find((x) => x.id === shown);
  const status = (x: Exception) => <><Chip tone={exceptionStates[x.status][1]}>{exceptionStates[x.status][0]}</Chip>{x.used_at && <span className="soft"> {fullTime(x.used_at)}</span>}</>;
  return (
    <>
      {!client && <Tools><SearchBox label="Client or number" value={text} onChange={setText} />{!branch && <OfficeTool value={office} onChange={setOffice} />}</Tools>}
      <Table label="Exceptions" rows={list.data?.items} rowKey={(x) => x.id} problem={list.problem?.text} empty={client ? 'This client has no exception.' : 'No exception was approved here.'} columns={[
        { name: 'Client', cell: (x) => <Who of={x.client} plain={client !== undefined} /> }, { name: 'Up to', right: true, cell: (x) => `${x.currency} ${amount(x.amount)}` }, { name: 'On', cell: (x) => fullDay(x.on) },
        { name: 'Reason', cell: (x) => <>{exceptionReasons[x.reason]}{x.note && <><br /><span className="soft">{x.note}</span></>}</> }, { name: 'Asked by', cell: (x) => x.made.asked_by }, { name: 'Approved by', cell: (x) => x.made.approved_by.join(', ') },
        { name: 'Status', cell: status }, { name: '', cell: (x) => x.files.length > 0 && <Button aria-label={`Papers of the exception for ${x.client.name}`} onClick={() => setShown(shown === x.id ? undefined : x.id)}>Papers</Button> },
      ]} />
      {list.data && (!client || pages.previous || list.data.next) && <NewestFirst pages={pages} next={list.data.next} />}
      {one && <FileList from={{ exception: one.id }} files={one.files} />}
    </>
  );
}

/** Payments that a limit or a block refused, the newest first. */
export function StoppedPayments({ branch, by, today }: { branch?: string; by?: string; today?: string }) {
  const [office, setOffice] = useState<Choice>();
  const [text, setText] = useState('');
  const search = useCalm(text);
  const [from, setFrom] = useState(today ?? '');
  const below = branch ?? office?.id;
  const key = `stopped ${below} ${by} ${search} ${from}`;
  const pages = usePages(key);
  const list = useLoad(`${key} ${pages.cursor}`, (signal) => core.GET('/stopped-payments', { params: { query: { below, by, search: search || undefined, from: from || undefined, cursor: pages.cursor, limit: 25 } }, signal }));
  useFresh(list.again);
  return (
    <>
      <Tools>
        <SearchBox label="Client or number" value={text} onChange={setText} />
        {!branch && !by && <OfficeTool value={office} onChange={setOffice} />}
        <TextField label="From" type="date" value={from} onChange={(e) => setFrom(e.target.value)} />
      </Tools>
      <Table label="Stopped payments" rows={list.data?.items} rowKey={(s) => s.id} problem={list.problem?.text} empty="Nothing was stopped." columns={[
        { name: 'Client', cell: (s) => <Who of={s.client} /> }, { name: 'Time', cell: (s) => fullTime(s.at) }, { name: 'Where', cell: (s) => <>{s.office.name}<br /><span className="soft">{channels[s.channel][0]}{s.staff ? `, ${s.staff}` : ''}</span></> },
        { name: 'What', cell: (s) => (s.cash ? 'Cash' : 'Transfer') }, { name: 'Amount', right: true, cell: (s) => `${s.currency} ${amount(s.amount)}` }, { name: 'Was possible', right: true, cell: (s) => (s.possible ? amount(s.possible) : '') },
        ...(by ? [] : [{ name: 'Stopped by', cell: (s: Schemas['StoppedPayment']) => s.name }]),
      ]} />
      {list.data && <NewestFirst pages={pages} next={list.data.next} />}
    </>
  );
}

/** Blocks of clients. With a branch, those that touch it, also from its district. */
export function ClientBlocks({ branch, open }: { branch?: string; open?: (b: Block) => string }) {
  const [office, setOffice] = useState<Choice>();
  const [state, setState] = useState<State>('active');
  const below = branch ?? office?.id;
  const key = `blocks ${below} ${state}`;
  const pages = usePages(key);
  const list = useLoad(`${key} ${pages.cursor}`, (signal) => core.GET('/client-blocks', { params: { query: { below, state, cursor: pages.cursor, limit: 25 } }, signal }));
  useFresh(list.again);
  return (
    <>
      <Tools>
        {!branch && <OfficeTool value={office} onChange={setOffice} />}
        <Pills label="Which blocks" value={state} onChange={setState} options={pickedStates} />
      </Tools>
      <Table label="Client blocks" rows={list.data?.items} rowKey={(b) => b.id} problem={list.problem?.text} empty={state === 'active' ? 'No clients are blocked now.' : 'Nothing here.'} columns={[
        { name: 'Office', cell: (b) => (open ? <Link href={open(b)}>{placesOf(b.offices)}</Link> : placesOf(b.offices)) }, { name: 'Who', cell: whoOf }, { name: 'What is stopped', cell: (b) => levels[b.level] }, { name: 'Reason', cell: (b) => reasons[b.reason] },
        { name: 'From', cell: (b) => fullTime(b.starts_at) }, { name: 'Until', cell: (b) => <>{fullTime(b.ends_at)}{b.urgent && <><br /><Chip tone="wait">Not confirmed yet</Chip></>}</> }, { name: 'Stopped', right: true, cell: (b) => b.stopped },
      ]} />
      {list.data && <NewestFirst pages={pages} next={list.data.next} />}
    </>
  );
}
