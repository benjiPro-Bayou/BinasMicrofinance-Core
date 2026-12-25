'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, ButtonLink, CheckField, Chip, Fields, Figures, Note, PageHead, SelectField, Table, Tabs, TextArea, TextField, type Column, type Tone } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { correcting } from '@binas/staff-web/correcting';
import { useForm, useFresh, useLoad, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { newId } from '@binas/staff-web/new-id';
import { Form, fullDay, Loaded } from '@binas/staff-web/parts';
import { stateOf, votesOf, waitingFor } from '@binas/staff-web/requests';
import { useOffice } from '../../../shared/cash/data';

type Request = Schemas['Approval'];
type Meeting = Schemas['CommitteeMeeting'];
const right = 'committee.meeting.save';
const states: Record<Meeting['state'], [string, Tone]> = { planned: ['Planned', 'wait'], held: ['Held', 'good'], cancelled: ['Cancelled', 'off'] };

/** What the credit committee has to decide, who voted how, and when it meets. */
export function Committee() {
  const waiting = useRequests('to_check');
  const done = useRequests('done');
  const meetings = useLoad('meetings', (signal) => core.GET('/committee/meetings', { params: { query: { limit: 50 } }, signal }));
  useFresh(meetings.again);
  const { makes } = useRights();
  const [edit, setEdit] = useState<Meeting | 'new' | undefined>(() => (correcting()?.action === right ? 'new' : undefined));
  const [tab, setTab] = useState(edit ? 2 : 0);
  const planned = meetings.data?.items.filter((m) => m.state === 'planned') ?? [];
  const next = planned.at(-1);
  const plan = makes(right) && <Button look="main" onClick={() => { setTab(2); setEdit('new'); }}>New meeting</Button>;
  return (
    <>
      <PageHead title="Credit committee">{plan}</PageHead>
      <Figures items={[
        { name: 'Wait for your vote', value: waiting.data ? String(waiting.data.items.length) : '…', note: waiting.data?.items[0] ? `Oldest: ${waitingFor(waiting.data.items[0].asked_at)}` : 'Nothing at this moment' },
        { name: 'Next meeting', value: next ? fullDay(next.held_on) : 'None', note: next ? `${next.starts_at}, ${next.place}` : 'No meeting is planned' },
      ]} />
      <p className="soft">Everybody votes once and does not see a loan of an own client here. Which loans come to the committee, and how many votes they need, stands in the product and in the rules for checkers.</p>
      <Tabs label="Credit committee" open={tab} onOpen={setTab} items={[
        { name: 'To vote', content: <Votes label="To vote" from={waiting} vote /> },
        { name: 'You voted', content: <Votes label="You voted" from={done} /> },
        { name: 'Meetings', content: (
          <>
            {edit && <MeetingForm key={edit === 'new' ? edit : edit.id} of={edit === 'new' ? undefined : edit} close={() => { setEdit(undefined); meetings.again(); }} />}
            <Meetings from={meetings} edit={makes(right) ? setEdit : undefined} />
          </>
        ) },
      ]} />
    </>
  );
}

function useRequests(list: 'to_check' | 'done') {
  const found = useLoad(`committee ${list}`, (signal) => core.GET('/requests', { params: { query: { list, kind: 'committee', limit: 100 } }, signal }));
  useFresh(found.again);
  return found;
}

function Votes({ label, from, vote }: { label: string; from: ReturnType<typeof useRequests>; vote?: boolean }) {
  const place = (r: Request) => `/branch-manager/to-check/${r.id}`;
  const columns: Column<Request>[] = [
    { name: 'Client', cell: (r) => <Link href={place(r)}>{r.name}</Link> },
    { name: 'Amount', right: true, cell: (r) => r.amount && amount(r.amount) },
    { name: 'Office', cell: (r) => r.office?.name },
    { name: 'Votes', cell: (r) => {
      const votes = ([['Yes', r.yes], ['No', r.votes?.no], ['No opinion', r.votes?.abstained]] as const).filter(([, who]) => who?.length);
      return votes.length ? votes.map(([word, who]) => <div key={word}>{word}: {who!.join(', ')}</div>) : 'Nobody voted yet';
    } },
    { name: 'Result', cell: (r) => <span className="row"><Chip tone={stateOf(r)[1]}>{stateOf(r)[0]}</Chip>{r.state === 'waiting' && <span className="soft">{votesOf(r)}</span>}</span> },
    ...(vote ? [{ name: '', cell: (r: Request) => <ButtonLink href={place(r)}>Vote</ButtonLink> }] : []),
  ];
  return <Table label={label} rows={from.data?.items} rowKey={(r) => r.id} problem={from.problem?.text} columns={columns} empty={vote ? 'No loan waits for your vote.' : 'You have not voted yet.'} />;
}

function Meetings({ from, edit }: { from: { data?: Schemas['CommitteeMeetingList']; problem?: { text: string } }; edit?: (m: Meeting) => void }) {
  return (
    <Table label="Meetings" rows={from.data?.items} rowKey={(m) => m.id} problem={from.problem?.text} empty="There was no meeting yet." columns={[
      { name: 'Day', cell: (m) => fullDay(m.held_on) }, { name: 'Time', cell: (m) => m.starts_at }, { name: 'Place', cell: (m) => m.place }, { name: 'Office', cell: (m) => m.office.name },
      { name: 'Members', cell: (m) => m.members.map((x) => x.name).join(', ') }, { name: 'State', cell: (m) => <Chip tone={states[m.state][1]}>{states[m.state][0]}</Chip> }, { name: 'What was decided', cell: (m) => m.note },
      ...(edit ? [{ name: '', cell: (m: Meeting) => m.state === 'planned' && <Button onClick={() => edit(m)}>Change</Button> }] : []),
    ]} />
  );
}

/** Plans a meeting. Afterwards the same form takes what was decided. */
function MeetingForm({ of, close }: { of?: Meeting; close: () => void }) {
  const { office } = useOffice();
  const back = correcting()?.action === right ? correcting()?.content.office_id as string | undefined : undefined;
  const at = of?.office.id ?? back ?? office?.id ?? '';
  const members = useLoad<Schemas['NamedList']>(`members ${at}`, async (signal) => (at ? core.GET('/committee/members', { params: { query: { office: at } }, signal }) : {}));
  return <Loaded from={members}>{({ items }) => <Known key={at} of={of} at={at} may={items} close={close} />}</Loaded>;
}

function Known({ of, at, may, close }: { of?: Meeting; at: string; may: Schemas['Named'][]; close: () => void }) {
  const [id] = useState(() => correcting()?.id ? correcting()!.address.split('/').at(-1)! : of?.id ?? newId());
  const { f, set } = useForm({ held_on: of?.held_on ?? '', starts_at: of?.starts_at ?? '10:00', place: of?.place ?? '', members: of?.members.map((m) => m.id) ?? may.map((m) => m.id), note: of?.note ?? '', state: of?.state ?? 'planned' as Meeting['state'], version: of?.version ?? 0 }, right);
  const saving = useSaving(right);
  const people = [...may, ...(of?.members.filter((m) => !may.some((x) => x.id === m.id)) ?? [])];
  return (
    <>
      {people.length < 2 && <Note tone="wait">At least two persons need a role that votes in the credit committee.</Note>}
      <Form title={of ? `Meeting of ${fullDay(of.held_on)}` : 'New meeting'} right={right} saving={saving} fields={['held_on', 'starts_at', 'place', 'members', 'note', 'state']} onCancel={close} onSave={async () => {
        const body = { ...f, office_id: at, place: f.place.trim(), note: f.note.trim() || undefined };
        if (!body.held_on) return saving.miss('held_on');
        if (await saving.save({ id, ...body }, (header) => core.PUT('/committee/meetings/{id}', { params: { path: { id }, header }, body }))) close();
      }}>
        <Fields>
          <TextField label="Day" type="date" required value={f.held_on} onChange={(e) => set('held_on', e.target.value)} problem={saving.at('held_on')} />
          <TextField label="Time" type="time" required value={f.starts_at} onChange={(e) => set('starts_at', e.target.value)} problem={saving.at('starts_at')} />
          <TextField label="Place" required maxLength={100} value={f.place} onChange={(e) => set('place', e.target.value)} problem={saving.at('place')} />
          {(of || f.version > 0) && <SelectField label="State" value={f.state} onChange={(e) => set('state', e.target.value as Meeting['state'])} options={Object.entries(states).map(([value, [name]]) => ({ value, name }))} problem={saving.at('state')} />}
        </Fields>
        <fieldset className="choices">
          <legend>Members</legend>
          {people.map((p) => <CheckField key={p.id} label={p.name} checked={f.members.includes(p.id)} onChange={(e) => set('members', e.target.checked ? [...f.members, p.id] : f.members.filter((x) => x !== p.id))} />)}
        </fieldset>
        {saving.within('members') && <Note tone="bad">{saving.within('members')}</Note>}
        {(of || f.version > 0) && <TextArea label="What was decided" maxLength={2000} value={f.note} onChange={(e) => set('note', e.target.value)} problem={saving.at('note')} hint="Needed when the meeting was held" />}
        <p className="soft">The members get a message when the meeting is approved, and again when day, time or place change.</p>
      </Form>
    </>
  );
}
