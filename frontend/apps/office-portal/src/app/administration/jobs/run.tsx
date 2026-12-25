'use client';

import { useEffect, useState } from 'react';
import { Button, Chip, Figures, Note, Table, type Tone } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { useLoad, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { fullDay, fullTime, Loaded, Went } from '@binas/staff-web/parts';

type State = Schemas['JobState'];
type Row = { key: string; order: number; step: Schemas['JobRunStep']; part?: Schemas['JobPart'] };
const states: Record<State, [string, Tone]> = { waiting: ['Waits', 'off'], running: ['Runs', 'wait'], failed: ['Failed', 'bad'], done: ['Success', 'good'] };
export const StateOf = ({ state, troubles = 0 }: { state: State; troubles?: number }) => (
  <div className="row"><Chip tone={states[state][1]}>{states[state][0]}</Chip>{troubles > 0 && <Chip tone="bad">{troubles === 1 ? '1 record failed' : `${troubles} records failed`}</Chip>}</div>
);

/** Looks again every few seconds while something runs. */
export function useWatch(runs: boolean, again: () => void) {
  useEffect(() => {
    if (!runs) return;
    const every = setInterval(again, 3000);
    return () => clearInterval(every);
  }, [runs, again]);
}

const clock = (moment?: string) => (moment ? fullTime(moment).split(', ')[1] : '');

export function took(from: string, until?: string) {
  if (!until) return 'Not finished';
  const seconds = Math.round((Date.parse(until) - Date.parse(from)) / 1000);
  if (seconds < 60) return seconds < 1 ? 'Under 1 second' : `${seconds} seconds`;
  const minutes = Math.round(seconds / 60);
  return minutes < 60 ? `${minutes} min` : `${Math.floor(minutes / 60)} h ${minutes % 60} min`;
}

/** A step with a part for each office has hundreds of them, which no browser shows quickly. */
const shownAtFirst = 20;

/** One run of a job: its steps in their order and the parts of each. */
export function Run({ id }: { id: string }) {
  const run = useLoad(`run ${id}`, (signal) => core.GET('/job-runs/{id}', { params: { path: { id } }, signal }));
  const saving = useSaving();
  const { makes } = useRights();
  const [all, setAll] = useState(false);
  useWatch(run.data?.run.state === 'running', run.again);
  const repeat = async (part: string) => {
    await saving.save({ part }, (header) => core.POST('/job-parts/{id}/again', { params: { path: { id: part }, header } }));
    run.again();
  };
  return (
    <Loaded from={run}>{({ run: r, name, steps }) => {
      const parts = steps.flatMap((s) => s.parts);
      // Parts that are not ready are always there.
      const shown = (s: Row['step']) => s.parts.filter((p, n) => all || n < shownAtFirst || p.state !== 'done');
      const hidden = steps.reduce((sum, s) => sum + s.parts.length - shown(s).length, 0);
      const rows = steps.flatMap((s, n): Row[] => (s.parts.length ? shown(s).map((p) => ({ key: p.id, order: n + 1, step: s, part: p })) : [{ key: String(n), order: n + 1, step: s }]));
      const troubles = parts.flatMap((p) => p.troubles);
      const goal = r.job === 'day_end';
      return (
        <>
          <Figures items={[
            { name: name, value: states[r.state][0], note: goal ? `Business date ${fullDay(r.business_date)}` : fullDay(r.business_date) },
            { name: 'Ready', value: r.ended_at ? clock(r.ended_at)! : 'Not yet', note: goal ? 'Goal: before 06:00' : r.ended_at && fullTime(r.ended_at) },
            { name: 'Time needed', value: took(r.started_at, r.ended_at), note: `Started ${fullTime(r.started_at)}, ${r.by_hand ? 'by hand' : 'by itself'}` },
            { name: 'Parts ready', value: `${parts.filter((p) => p.state === 'done').length} of ${parts.length}`, note: `${parts.reduce((sum, p) => sum + p.repeated, 0)} run again` },
          ]} />
          {r.state === 'failed' && <Note tone="bad">{goal ? 'The day end waits for a person, and the business date stays. ' : 'This job waits for a person. '}Correct the cause, then ask to run the failed part again; a second person approves it. What is ready is not done again.</Note>}
          <Went saving={saving} />
          <Table label="Steps and parts" rows={rows} rowKey={(x) => x.key} columns={[
            { name: 'Step', cell: (x) => `${x.order}. ${x.step.text}` },
            { name: 'Part', cell: (x) => x.part?.name ?? '' },
            { name: 'Records', right: true, cell: (x) => (x.part?.records ? x.part.records.toLocaleString('en-US') : '') },
            { name: 'Started', cell: (x) => clock(x.part?.started_at) },
            { name: 'Ended', cell: (x) => clock(x.part?.ended_at) },
            { name: 'Result', cell: (x) => (x.step.later ? <Chip tone="off">{`Comes with: ${x.step.later}`}</Chip> : <><StateOf state={x.part?.state ?? x.step.state} troubles={x.part?.troubles.length} />{x.part?.error && <span className="soft">{x.part.error}</span>}</>) },
            { name: '', cell: (x) => (x.part?.state === 'failed' && makes('jobs.part.again') ? <Button disabled={saving.busy} aria-label={`Run again: ${x.step.text}, ${x.part.name}`} onClick={() => void repeat(x.part!.id)}>Run again</Button> : null) },
          ]} />
          {hidden > 0 && <div className="row"><Button onClick={() => setAll(true)}>Show {hidden.toLocaleString('en-US')} more parts that are ready</Button></div>}
          {troubles.length > 0 && <Table label="Records that failed" rows={troubles} rowKey={(t) => t.record_id} columns={[{ name: 'Record', cell: (t) => <span className="num">{t.record_id}</span> }, { name: 'Why', cell: (t) => t.error }]} />}
          <Note>The work is cut into parts that run at the same time. When a part fails, only this part runs again, and nothing is done twice. When one record fails, it is listed here and the others go on.</Note>
        </>
      );
    }}</Loaded>
  );
}
