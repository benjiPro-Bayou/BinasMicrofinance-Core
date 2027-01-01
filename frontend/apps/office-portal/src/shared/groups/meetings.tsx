'use client';

import { useState } from 'react';
import { Button, ButtonLink, Card, CheckField, Chip, Details, Note, Pills, Table, TextArea } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { dayName, rhythm } from '@binas/staff-web/clients/words';
import { core } from '@binas/staff-web/core';
import { corrected, keyAfter } from '@binas/staff-web/correcting';
import { useLoad, usePages, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { Form, fullDay, Loaded, NewestFirst } from '@binas/staff-web/parts';
import type { Known } from './group';
import { newSchedule, ScheduleFields, toSchedule } from './schedule';

type Came = Schemas['Attendance'];
const came: Record<Came, string> = { present: 'Present', late: 'Late', absent: 'Absent', leave: 'On leave' };
const listRight = 'groups.meeting.save';
const planRight = 'groups.group.save';

export function Meetings({ g, again, day: asked }: Known & { day?: string }) {
  const { group: { id, kind }, schedule: s, later_schedule: later } = g;
  const { makes } = useRights();
  const [day, setDay] = useState(() => asked ?? keyAfter(corrected(listRight)?.address, 'meetings'));
  const [plan, setPlan] = useState(() => corrected(planRight, '/schedule') !== undefined);
  const pages = usePages(id);
  const list = useLoad(`held ${id} ${pages.cursor}`, (signal) => core.GET('/groups/{id}/meetings', { params: { path: { id }, query: { cursor: pages.cursor, limit: 25 } }, signal }));
  const center = kind === 'center';
  const write = makes(listRight) && !center;
  return (
    <>
      <Card title="When it meets" right={<span className="row">{makes('collections.sheet.save') && <ButtonLink href={`/back-office/collection-sheets/new?group=${id}`}>Collection sheet</ButtonLink>}{makes(planRight) && g.may_change && !plan && <Button onClick={() => setPlan(true)}>Change</Button>}</span>}>
        <Details items={[
          ['Repeats', s ? rhythm(s) : g.with_center ? 'When its center meets' : 'No meetings'], ...(s?.place ? [['Place', s.place] as [string, string]] : []),
          ...(later ? [[`From ${fullDay(later.starts_on)}`, rhythm(later)] as [string, string]] : []), ['Next meetings', g.next_meetings.map(dayName).join(', ') || 'None'],
        ]} />
      </Card>
      {plan && <Plan g={g} close={() => setPlan(false)} done={() => { setPlan(false); again(); }} />}
      {write && g.missing_lists.length > 0 && !day && (
        <Note tone="wait">Who came is not written down yet: <span className="row">{g.missing_lists.map((d) => <Button key={d} onClick={() => setDay(d)}>{dayName(d)}</Button>)}</span></Note>
      )}
      {day && !center && <WhoCame key={day} id={id} day={day} close={() => setDay(undefined)} done={() => { setDay(undefined); list.again(); again(); }} />}
      <Loaded from={list}>{({ items, next }) => (
        <>
          <Table label="Meetings that took place" rows={items} rowKey={(m) => m.day} empty="No meeting is written down yet." columns={[
            { name: 'Meeting', cell: (m) => (center ? fullDay(m.day) : <button type="button" className="text-button" onClick={() => setDay(m.day)}>{fullDay(m.day)}</button>) },
            ...(center ? [{ name: 'Groups', right: true, cell: (m: Schemas['GroupMeeting']) => m.groups }] : []),
            { name: 'Present', right: true, cell: (m) => m.present }, { name: 'Late', right: true, cell: (m) => m.late }, { name: 'Absent', right: true, cell: (m) => m.absent }, { name: 'On leave', right: true, cell: (m) => m.leave },
            { name: 'Note', cell: (m) => m.note },
          ]} />
          {(next || pages.previous) && <NewestFirst pages={pages} next={next} />}
        </>
      )}</Loaded>
      {center && <Note>Each group of a center writes down who came. The sums of all groups stand here.</Note>}
    </>
  );
}

function Plan({ g, close, done }: { g: Known['g']; close: () => void; done: () => void }) {
  const { id, center, kind } = g.group;
  const back = corrected(planRight, '/schedule')?.content.schedule as Schemas['GroupSchedule'] | undefined;
  // The present one goes on in its rhythm, because its first meeting is over.
  const now = back ?? g.later_schedule ?? (g.schedule && { ...g.schedule, starts_on: g.goes_on ?? '' });
  const [own, setOwn] = useState(now !== undefined || !g.with_center);
  const [schedule, setSchedule] = useState(() => newSchedule(now));
  const saving = useSaving(undefined, '/schedule');
  return (
    <Form title="Change the meetings" right={planRight} saving={saving} onCancel={close} fields={['starts_on', 'time', 'every', 'place'].map((n) => `schedule.${n}`)} onSave={async () => {
      const body = { version: g.version, schedule: own ? toSchedule(schedule) : undefined };
      if (await saving.save({ id, ...body }, (header) => core.PUT('/groups/{id}/schedule', { params: { path: { id }, header }, body }))) done();
    }}>
      <CheckField label={`The ${kind} has its own meetings`} checked={own} onChange={(e) => setOwn(e.target.checked)} />
      {own ? <ScheduleFields value={schedule} onChange={setSchedule} at={(name) => saving.at(`schedule.${name}`)} /> : <Note>{center ? 'From today on it meets when its center does.' : 'From today on there are no meetings.'}</Note>}
      <Note>Days that are over stay as they were.</Note>
    </Form>
  );
}

function WhoCame(props: { id: string; day: string; close: () => void; done: () => void }) {
  const { id, day } = props;
  const list = useLoad(`came ${id} ${day}`, (signal) => core.GET('/groups/{id}/meetings/{day}', { params: { path: { id, day } }, signal }));
  return <Loaded from={list}>{(m) => <Attendance {...props} of={m} />}</Loaded>;
}

function Attendance({ id, day, of, close, done }: { id: string; day: string; of: Schemas['GroupMeetingFull']; close: () => void; done: () => void }) {
  const back = corrected(listRight, day)?.content as Schemas['GroupMeetingInput'] | undefined;
  // Most people come, so only the others need a touch.
  const [answers, setAnswers] = useState<Record<string, Came>>(() => Object.fromEntries(of.members.map((m) => [m.id, back?.members.find((x) => x.id === m.id)?.came ?? m.came ?? 'present'])));
  const [note, setNote] = useState(back?.note ?? of.note ?? '');
  const saving = useSaving(undefined, day);
  const count = (what: Came) => Object.values(answers).filter((a) => a === what).length;
  return (
    <Form title={`Who came on ${dayName(day)}`} right={listRight} saving={saving} onCancel={close} fields={['note']} onSave={async () => {
      const body = { version: of.version, note: note.trim() || undefined, members: of.members.map((m) => ({ id: m.id, came: answers[m.id]! })) };
      if (await saving.save({ id, day, ...body }, (header) => core.PUT('/groups/{id}/meetings/{day}', { params: { path: { id, day }, header }, body }))) done();
    }}>
      {!of.planned && of.version === 0 && <Note tone="wait">No meeting was planned on this day.</Note>}
      <ul className="file-list">{of.members.map((m) => (
        <li key={m.id}><span><strong>{m.name}</strong> <span className="soft num">{m.number}</span></span><Pills label={`How ${m.name} came`} value={answers[m.id]!} onChange={(value) => setAnswers({ ...answers, [m.id]: value })} options={Object.entries(came).map(([value, name]) => ({ value: value as Came, name }))} /></li>
      ))}</ul>
      <p aria-live="polite">{(Object.keys(came) as Came[]).map((what) => <span key={what}><Chip tone={what === 'present' ? 'good' : what === 'absent' ? 'bad' : 'off'}>{came[what]} {count(what)}</Chip> </span>)}</p>
      <TextArea label="Note" maxLength={500} value={note} onChange={(e) => setNote(e.target.value)} problem={saving.at('note')} />
    </Form>
  );
}
