'use client';

import { useState } from 'react';
import { Button, Card, Chip, Details, Fields, Note, SelectField, Table, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { useForm, useLoad, usePages, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { newId } from '@binas/staff-web/new-id';
import { Form, fullDay, Loaded, NewestFirst, SentForApproval } from '@binas/staff-web/parts';

const take = 'surveys.survey.take';

/** Questions with a score, such as how poor a household is, and how that changes. */
export function Surveys({ id, open, today }: { id: string; open: boolean; today: string }) {
  const { makes } = useRights();
  const pages = usePages(id);
  const list = useLoad(`surveys ${id} ${pages.cursor}`, (signal) => core.GET('/clients/{id}/surveys', { params: { path: { id }, query: { cursor: pages.cursor, limit: 25 } }, signal }));
  const [seen, setSeen] = useState<string>();
  return (
    <>
      <Loaded from={list}>{({ items, next, waits }) => (
        <>
          {waits && <Note tone="wait"><SentForApproval of={waits} /></Note>}
          <Table label="Surveys" rows={items} rowKey={(s) => s.id} empty="No survey was taken yet." columns={[
            { name: 'Survey', cell: (s) => <button type="button" className="text-button" onClick={() => setSeen(s.id)}>{s.name}</button> },
            { name: 'Taken on', cell: (s) => fullDay(s.taken_on) },
            { name: 'By', cell: (s) => s.by },
            { name: 'Score', right: true, cell: (s) => s.score },
            { name: 'What it means', cell: (s) => (s.crossed_out ? <Chip tone="off">Does not count</Chip> : s.reading) },
          ]} />
          {(next || pages.previous) && <NewestFirst pages={pages} next={next} />}
        </>
      )}</Loaded>
      {seen && <Taken key={seen} client={id} id={seen} may={open && makes('surveys.survey.cross_out')} done={list.again} />}
      {open && makes(take) && <Take client={id} today={today} done={list.again} />}
    </>
  );
}

function Taken({ client, id, may, done }: { client: string; id: string; may: boolean; done: () => void }) {
  const right = 'surveys.survey.cross_out';
  const path = { id: client, survey: id };
  const one = useLoad(`taken ${id}`, (signal) => core.GET('/clients/{id}/surveys/{survey}', { params: { path }, signal }));
  const { f, set } = useForm({ reason: '' }, right);
  const saving = useSaving();
  return (
    <Loaded from={one}>{({ survey, answers }) => (
      <>
        <Card title={`${survey.name}, ${fullDay(survey.taken_on)}`}><Details items={answers.map((a) => [a.question, `${a.answer} (${a.score})`])} /></Card>
        {survey.crossed_out ? <Note>Does not count: {survey.crossed_out}</Note> : may && (
          <Form title="This survey is wrong" action="Send for approval" right={right} saving={saving} fields={['reason']} onSave={async () => {
            const body = { version: survey.version, reason: f.reason };
            if (await saving.save({ id, ...body }, (header) => core.POST('/clients/{id}/surveys/{survey}/cross-out', { params: { path, header }, body }))) { one.again(); done(); }
          }}>
            <Fields><TextField label="Why it does not count" required maxLength={200} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={saving.at('reason')} /></Fields>
          </Form>
        )}
      </>
    )}</Loaded>
  );
}

function Take({ client, today, done }: { client: string; today: string; done: () => void }) {
  const surveys = useLoad('surveys', (signal) => core.GET('/surveys', { signal }));
  const [chosen, setChosen] = useState('');
  const [round, setRound] = useState(0);
  return (
    <Loaded from={surveys}>{({ items }) => {
      const survey = items.find((s) => s.id === chosen);
      if (!items.length) return <Note>There is no survey to take. They are made under System, All, Surveys.</Note>;
      return (
        <>
          <Fields><SelectField label="Take a survey" value={chosen} onChange={(e) => setChosen(e.target.value)} options={[{ value: '', name: 'Choose' }, ...items.map((s) => ({ value: s.id, name: s.name }))]} /></Fields>
          {survey && <Questions key={`${survey.id} ${round}`} client={client} survey={survey} today={today} done={() => { setRound(round + 1); setChosen(''); done(); }} />}
        </>
      );
    }}</Loaded>
  );
}

function Questions({ client, survey: s, today, done }: { client: string; survey: Schemas['Survey']; today: string; done: () => void }) {
  const [id] = useState(newId);
  const [day, setDay] = useState(today);
  const [answers, setAnswers] = useState<string[]>(() => s.questions.map(() => ''));
  const saving = useSaving();
  const open = answers.includes('');
  const answer = (n: number, value: string) => setAnswers(answers.map((a, i) => (i === n ? value : a)));
  return (
    <Form title={s.name} right={take} saving={saving} wrong={open} fields={['taken_on']} onSave={async () => {
      const body = { survey_id: s.id, survey_version: s.version, taken_on: day, answers: answers.map(Number) };
      if (await saving.save({ id, ...body }, (header) => core.PUT('/clients/{id}/surveys/{survey}', { params: { path: { id: client, survey: id }, header }, body }))) done();
    }}>
      {s.description && <p className="soft">{s.description}</p>}
      <Fields>
        <TextField label="Taken on" type="date" required max={today} value={day} onChange={(e) => setDay(e.target.value)} problem={saving.at('taken_on')} />
        {s.questions.map((q, n) => <SelectField key={q.question} label={q.question} required value={answers[n]!} onChange={(e) => answer(n, e.target.value)} options={[{ value: '', name: 'Choose' }, ...q.answers.map((name, i) => ({ value: String(i), name }))]} />)}
      </Fields>
      {open && <p className="soft">Every question needs an answer.</p>}
    </Form>
  );
}
