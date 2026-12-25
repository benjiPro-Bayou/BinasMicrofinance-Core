'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Card, Chip, Details, Fields, Figures, Note, PageHead, Pills, Table, Tabs, TextField, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { clientsOf, findClients, placeOfClient } from '@binas/staff-web/clients/find';
import { core } from '@binas/staff-web/core';
import { corrected } from '@binas/staff-web/correcting';
import { useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { Several } from '@binas/staff-web/limits/forms';
import { madeBy, StateChip, StoppedPayments } from '@binas/staff-web/limits/lists';
import { filled, fromField, languageName, levels, placesOf, reasons, toField, whoOf, type Level } from '@binas/staff-web/limits/words';
import { useRights } from '@binas/staff-web/me';
import { Form, fullTime, Loaded } from '@binas/staff-web/parts';
import { useBlockRules } from '../parts';

type Full = Schemas['ClientBlockFull'];
type Known = { full: Full; done: () => void };
const right = 'limits.block.save';

export function OneBlock({ id }: { id: string }) {
  const one = useLoad(id, (signal) => core.GET('/client-blocks/{id}', { params: { path: { id } }, signal }));
  return <Loaded from={one}>{(full) => <Block key={full.block.version} full={full} done={one.again} />}</Loaded>;
}

function Block(known: Known) {
  const { block: b, clients } = known.full;
  const { makes } = useRights();
  const over = b.state === 'ended';
  const tabs = [
    { name: 'Overview', content: <Overview {...known} /> },
    { name: 'Channels', content: <Channels level={b.level} /> },
    { name: 'Stopped', content: <StoppedPayments by={b.id} /> },
    ...(!over && makes(right) ? [{ name: 'Change', content: b.urgent ? <Note>A second person confirms this block first. The request stands in To check.</Note> : <Change {...known} /> }] : []),
  ];
  const [at, setAt] = useState(() => (corrected(right) ? Math.max(0, tabs.findIndex((t) => t.name === 'Change')) : 0));
  return (
    <>
      <PageHead title={`${placesOf(b.offices)}, ${levels[b.level].toLowerCase()}`} crumb={<Link href="/administration/client-blocks">Client blocks</Link>}>
        <StateChip of={b.state} />{b.urgent && !over && <Chip tone="wait">Not confirmed yet</Chip>}
      </PageHead>
      {b.urgent && !over && <Note tone="wait">One person started this block. It ends on {fullTime(b.ends_at)} unless a second person confirms it{b.wanted_until ? `. Then it goes on until ${fullTime(b.wanted_until)}` : ''}.</Note>}
      <Figures items={[
        { name: 'Clients', value: String(clients), note: whoOf(b) }, { name: over ? 'Ended' : 'Until', value: fullTime(b.ends_at) }, { name: 'Payments stopped', value: String(b.stopped) }, { name: 'Clients who got the text', value: String(b.told) },
      ]} />
      <Tabs label="Client block" items={tabs} open={Math.min(at, tabs.length - 1)} onOpen={setAt} />
    </>
  );
}

function Overview({ full: { block: b, left_out, texts } }: Known) {
  return (
    <>
      <Card title="Block">
        <Details items={[
          ['Offices', placesOf(b.offices, 20)], ['Who', whoOf(b)], ['What is stopped', levels[b.level]], ['Reason', reasons[b.reason]], ...(b.note ? [['Why', b.note] as [string, string]] : []), ['From', fullTime(b.starts_at)], [b.state === 'ended' ? 'Ended' : 'Until', fullTime(b.ends_at)],
          ['Penalties for late payments', b.pause_penalties ? 'Paused' : 'Go on'], ...madeBy(b.made), ...(b.changed ? [['Last changed by', b.changed.asked_by] as [string, string]] : []), ...(b.end_reason ? [['Reason of the last change', b.end_reason] as [string, string]] : []),
        ]} />
      </Card>
      <Table label="Left out by name" rows={left_out} rowKey={(x) => x.client.id} empty="Nobody is left out." columns={[
        { name: 'Left out by name', cell: (x) => <Link href={placeOfClient(x.client)}>{x.client.name}</Link> }, { name: 'Number', cell: (x) => <span className="num">{x.client.number}</span> }, { name: 'Reason', cell: (x) => x.reason },
      ]} />
      <Card title="What clients read"><Details items={texts.map((t) => [languageName(t.language), filled(t.text, fullTime(b.ends_at))])} /></Card>
    </>
  );
}

const works: [string, Record<Level, string>, boolean][] = [
  ['Branch staff, in every branch', { services: 'Take and give money as usual, and open no new loans and accounts', money: 'Pay nothing out. They take deposits and repayments', access: 'Pay nothing out. They take deposits and repayments' }, true],
  ['Standing instructions', { services: 'Run as usual', money: 'Do not run', access: 'Do not run' }, true],
  ['Money that comes in', { services: 'Is accepted', money: 'Is accepted, also salaries', access: 'Is accepted, also salaries' }, true],
  ['Client app and online banking', { services: 'Show the text', money: 'Show the text, and repayment stays open', access: 'Do not open and show the text' }, false],
  ['Agents, cards and partners', { services: 'Work as usual', money: 'Pay nothing out', access: 'Pay nothing out' }, false],
];
const Channels = ({ level }: { level: Level }) => (
  <Table label="Channels" rows={works} rowKey={([name]) => name} columns={[{ name: 'Channel', cell: ([name]) => name }, { name: 'What happens', cell: ([, what]) => what[level] }, { name: 'In use', cell: ([, , on]) => <Chip tone={on ? 'good' : 'off'}>{on ? 'Yes' : 'Not yet'}</Chip> }]} />
);

type Out = Choice & { reason: string };
type Sent = Partial<Schemas['ClientBlockChange']>;

/** Another end, or other clients who are left out. */
function Change(known: Known) {
  const sent = corrected(right)?.content as Sent | undefined;
  const first = useLoad('left out', async () => ({ data: sent?.left_out ? (await clientsOf(sent.left_out.map((x) => x.client_id))).map((c) => ({ ...c, reason: sent.left_out!.find((x) => x.client_id === c.id)!.reason }))
    : known.full.left_out.map((x) => ({ id: x.client.id, name: x.client.name, note: x.client.number, reason: x.reason })) }));
  return <Loaded from={first}>{(out) => <ChangeForm {...known} first={out} sent={sent} />}</Loaded>;
}

function ChangeForm({ full: { block: b }, done, first, sent }: Known & { first: Out[]; sent?: Sent }) {
  const rules = useBlockRules().data;
  const [what, setWhat] = useState<'time' | 'end' | 'out'>(sent?.ends_now ? 'end' : sent && !sent.ends_at ? 'out' : 'time');
  const { f, set } = useForm({ reason: '' }, right);
  const [ends, setEnds] = useState(toField(sent?.ends_at ?? b.ends_at));
  const [out, setOut] = useState(first);
  const saving = useSaving();
  const { at } = saving;
  return (
    <>
      <Pills label="What changes" value={what} onChange={setWhat} options={[{ value: 'time', name: 'Another end' }, { value: 'end', name: 'End it now' }, { value: 'out', name: 'Who is left out' }]} />
      <Form title={what === 'time' ? 'Another end' : what === 'end' ? 'End it now' : 'Who is left out'} right={right} saving={saving} fields={['ends_at', 'reason', 'left_out', 'left_out.']} onSave={async () => {
        const body = { version: b.version, reason: f.reason, ends_now: what === 'end' || undefined, ends_at: what === 'time' ? fromField(ends) : undefined, left_out: out.map((c) => ({ client_id: c.id, reason: c.reason })) };
        if (await saving.save({ id: b.id, ...body }, (header) => core.PUT('/client-blocks/{id}/change', { params: { path: { id: b.id }, header }, body }))) done();
      }}>
        {what === 'time' && <Fields><TextField label="Ends" required type="datetime-local" value={ends} onChange={(e) => setEnds(e.target.value)} problem={at('ends_at')} hint={rules && `At most ${rules.most_days} days from now`} /></Fields>}
        {what === 'end' && <Note>After the approval the clients can take out money again.</Note>}
        {what === 'out' && (
          <Several label="Leave out by name" value={out} find={findClients()} problem={saving.within('left_out')} onChange={(all) => setOut(all.map((c) => ({ reason: '', ...c })))}
            more={(c, n) => <TextField label={`Why ${c.name} is left out`} required maxLength={200} value={out[n]?.reason ?? ''} onChange={(e) => setOut(out.map((x, i) => (i === n ? { ...x, reason: e.target.value } : x)))} />} />
        )}
        <Fields><TextField label="Reason" required maxLength={300} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={at('reason')} /></Fields>
      </Form>
    </>
  );
}
