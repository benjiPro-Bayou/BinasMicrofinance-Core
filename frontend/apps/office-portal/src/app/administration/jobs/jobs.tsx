'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, Card, Chip, Confirm, Details, Note, PageHead, Table, Tabs } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { useLoad, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { fullDay, fullTime, Loaded, Went } from '@binas/staff-web/parts';
import { Run, StateOf, useWatch } from './run';

type List = Schemas['JobList'];

export function Jobs() {
  const jobs = useLoad('jobs', (signal) => core.GET('/jobs', { signal }));
  useWatch(jobs.data?.items.some((j) => j.last_run?.state === 'running') ?? false, jobs.again);
  return (
    <>
      <PageHead title="Jobs" crumb="System" />
      <Loaded from={jobs}>{(list) => {
        const night = list.items.find((j) => j.job === 'day_end');
        return (
          <Tabs label="Jobs" items={[
            { name: 'Scheduler', content: <Scheduler list={list} again={jobs.again} /> },
            { name: 'Last night', content: night?.last_run ? <Run key={night.last_run.id} id={night.last_run.id} /> : <Note>No day end ran yet.</Note> },
            { name: 'Order', content: (
              <>
                <Table label="Steps of the day end" rows={night?.steps ?? []} rowKey={(s) => s.text} columns={[
                  { name: 'Step', cell: (s) => `${(night?.steps.indexOf(s) ?? 0) + 1}. ${s.text}` },
                  { name: '', cell: (s) => (s.later ? <Chip tone="off">{`Comes with: ${s.later}`}</Chip> : <Chip tone="good">Works</Chip>) },
                ]} />
                <Note>The order is part of the program, because another order would charge clients wrongly. When the ledger does not fit, the business date stays.</Note>
              </>
            ) },
            { name: 'Catch up', content: <CatchUp list={list} /> },
          ]} />
        );
      }}</Loaded>
    </>
  );
}

function Scheduler({ list, again }: { list: List; again: () => void }) {
  const { makes } = useRights();
  const [ask, setAsk] = useState<Schemas['Job']>();
  const saving = useSaving();
  const run = async () => {
    if (!ask) return;
    await saving.save({ job: ask.job }, (header) => core.POST('/jobs/{job}/run', { params: { path: { job: ask.job }, header } }));
    setAsk(undefined);
    again();
  };
  return (
    <>
      <Went saving={saving} />
      <Table label="Jobs" rows={list.items} rowKey={(j) => j.job} columns={[
        { name: 'Job', cell: (j) => <Link href={`/administration/jobs/${j.job}`}>{j.name}</Link> },
        { name: 'Next run', cell: (j) => (j.next_run ? fullTime(j.next_run) : j.active ? 'Runs now' : 'Switched off') },
        { name: 'Last run', cell: (j) => (j.last_run ? fullTime(j.last_run.started_at) : 'Never') },
        { name: 'Result', cell: (j) => j.last_run && <StateOf state={j.last_run.state} troubles={j.last_run.troubles} /> },
        { name: '', cell: (j) => (j.may_run && makes('jobs.job.run') ? <Button aria-label={`Run now: ${j.name}`} onClick={() => setAsk(j)}>Run now</Button> : null) },
      ]} />
      <Note>Totals of the ledger, the chain of the audit trail and waiting requests need no plan: they are done all the time.</Note>
      <Confirm open={ask !== undefined} title={`Run now: ${ask?.name}?`} action="Ask to run" busy={saving.busy} onClose={() => setAsk(undefined)} onConfirm={() => void run()}>
        <p>{ask?.job === 'day_end' ? `This ends ${fullDay(list.business_date)}. Everything after it belongs to the next day, and there is no way back. ` : ''}It starts when a second person approves.</p>
      </Confirm>
    </>
  );
}

function CatchUp({ list }: { list: List }) {
  const behind = Math.max(0, Math.round((Date.parse(list.today) - Date.parse(list.business_date)) / 86_400_000));
  return (
    <Card title="Days that wait">
      <Details items={[['Business date', fullDay(list.business_date)], ['Today', fullDay(list.today)], ['Days to end', behind === 0 ? 'None' : String(behind)]]} />
      <p>When the servers were off for some nights, the day ends follow one after the other by themselves. No day is left out, so interest is right for each day.</p>
    </Card>
  );
}
