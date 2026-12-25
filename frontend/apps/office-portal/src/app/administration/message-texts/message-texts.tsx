'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, Chip, Fields, Figures, Note, PageHead, SearchBox, SelectField, Table, Tabs, TextField, Tools, type Tone } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { useForm, useLoad, usePages, useSaving } from '@binas/staff-web/data';
import { channelNames, reasonText, waitText, type Channel } from '../../../shared/messages';
import { Form, fullTime, Loaded } from '@binas/staff-web/parts';

type State = Schemas['DeliveryState'];

export function MessageTexts() {
  const today = useLoad('today', (signal) => core.GET('/deliveries/today', { signal }));
  const n = (value?: number) => value?.toLocaleString('en') ?? '–';
  return (
    <>
      <PageHead title="Message texts" />
      {today.problem?.code === 'messages_away' && <Note tone="wait">{today.problem.text}</Note>}
      <Figures items={[
        { name: 'Sent today', value: n(today.data?.sent), note: 'All ways' },
        { name: 'Delivered', value: n(today.data?.delivered), note: 'Reported by the phone company' },
        { name: 'Second way used', value: n(today.data?.second), note: 'The first one failed' },
        { name: 'Failed', value: n(today.data?.failed), note: 'See Delivery' },
      ]} />
      <Tabs label="Message texts" items={[
        { name: 'Texts', content: <Texts /> },
        { name: 'Delivery', content: <Deliveries /> },
        { name: 'Quiet hours', content: <Quiet /> },
      ]} />
    </>
  );
}

function Texts() {
  const [text, setText] = useState('');
  const [way, setWay] = useState<Channel | ''>('');
  const list = useLoad('kinds', (signal) => core.GET('/message-kinds', { signal }));
  const fits = list.data?.items.filter((k) => `${k.name} ${k.group}`.toLowerCase().includes(text.trim().toLowerCase()) && (!way || k.first.includes(way) || k.second === way));
  return (
    <>
      <Tools>
        <SearchBox label="Name or event" value={text} onChange={setText} />
        <SelectField label="Way" value={way} onChange={(e) => setWay(e.target.value as Channel)} options={[{ value: '', name: 'All ways' }, { value: 'sms', name: 'SMS' }, { value: 'email', name: 'Email' }]} />
      </Tools>
      <Table label="Texts" rows={fits} rowKey={(k) => k.kind} problem={list.problem?.text} empty="No text fits this search." columns={[
        { name: 'Text', cell: (k) => <Link href={`/administration/message-texts/${k.kind}`}>{k.name}</Link> },
        { name: 'Event', cell: (k) => k.group },
        { name: 'First', cell: (k) => k.first.map((c) => channelNames[c]).join(' and ') || <Chip tone="wait">Not sent</Chip> },
        { name: 'If it fails', cell: (k) => k.second ? `${channelNames[k.second]}, ${waitText(k.second_after)}` : 'Nothing' },
        { name: 'Languages', cell: (k) => k.ready.join(', ') },
        { name: 'Version', cell: (k) => k.text_version || 'From the start' },
      ]} />
      <p>A new kind of message comes with the part of the system that sends it. Its text, languages and ways are changed here.</p>
    </>
  );
}

const states: Record<State, { name: string; tone: Tone }> = {
  waiting: { name: 'Waiting', tone: 'wait' },
  sent: { name: 'Sent', tone: 'info' },
  delivered: { name: 'Delivered', tone: 'good' },
  failed: { name: 'Failed', tone: 'bad' },
};

function Deliveries() {
  const [state, setState] = useState<State | ''>('');
  const [way, setWay] = useState<Channel | ''>('');
  const query = { state: state || undefined, connection: way || undefined };
  const key = JSON.stringify(query);
  const pages = usePages(key);
  const list = useLoad(`${key}${pages.cursor}`, (signal) => core.GET('/deliveries', { params: { query: { ...query, cursor: pages.cursor } }, signal }));
  const next = pages.next(list.data?.next);
  return (
    <>
      <Tools>
        <SelectField label="State" value={state} onChange={(e) => setState(e.target.value as State)} options={[{ value: '', name: 'All states' }, ...Object.entries(states).map(([value, s]) => ({ value, name: s.name }))]} />
        <SelectField label="Way" value={way} onChange={(e) => setWay(e.target.value as Channel)} options={[{ value: '', name: 'All ways' }, ...Object.entries(channelNames).map(([value, name]) => ({ value, name }))]} />
        <Button onClick={list.again}>Refresh</Button>
      </Tools>
      <Table label="Delivery" rows={list.data?.items} rowKey={(d) => d.id} problem={list.problem?.text} empty="No message fits this choice." columns={[
        { name: 'Message', cell: (d) => d.name },
        { name: 'To', cell: (d) => <span className="num">{d.to}</span> },
        { name: 'Way', cell: (d) => <>{d.channel ? channelNames[d.channel] : '–'}{d.second && ' (second way)'}</> },
        { name: 'Made', cell: (d) => <span className="num">{fullTime(d.created_at)}</span> },
        { name: 'State', cell: (d) => <><Chip tone={states[d.state].tone}>{states[d.state].name}</Chip>{d.problem && <> {reasonText(d.problem)}</>}</> },
        ...(list.data?.items.some((d) => d.test_text) ? [{ name: 'Text (test only)', cell: (d: Schemas['Delivery']) => d.test_text }] : []),
      ]} />
      {(next || pages.previous) && <div className="row"><Button disabled={!pages.previous} onClick={pages.previous}>Previous</Button><Button disabled={!next} onClick={next}>Next</Button></div>}
      <p>&quot;Sent&quot; means that the company took it, &quot;Delivered&quot; that it arrived on the phone. A mail server never reports that. The list goes back 400 days.</p>
    </>
  );
}

function Quiet() {
  const quiet = useLoad('quiet', (signal) => core.GET('/quiet-hours', { signal }));
  return <Loaded from={quiet}>{(q) => <QuietForm quiet={q} done={quiet.again} />}</Loaded>;
}

function QuietForm({ quiet, done }: { quiet: Schemas['QuietHours']; done: () => void }) {
  const { f, set } = useForm({ from: quiet.from, until: quiet.until }, 'messages.quiet_hours.save');
  const saving = useSaving();
  return (
    <Form right="messages.quiet_hours.save" title="Quiet hours" saving={saving} fields={['from', 'until']} onSave={async () => {
      const body = { ...f, version: quiet.version };
      if (await saving.save(body, (header) => core.PUT('/quiet-hours', { params: { header }, body }))) done();
    }}>
      <p>Reminders and bulk notices wait until the morning. Codes, security messages and payments go out at once, day and night.</p>
      <Fields>
        <TextField label="From" type="time" required value={f.from} onChange={(e) => set('from', e.target.value)} problem={saving.at('from')} />
        <TextField label="Until" type="time" required value={f.until} onChange={(e) => set('until', e.target.value)} problem={saving.at('until')} hint={`Time of ${quiet.time_zone}`} />
      </Fields>
    </Form>
  );
}
