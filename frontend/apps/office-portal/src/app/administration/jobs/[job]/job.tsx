'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Card, CheckField, Details, Fields, Note, PageHead, Table, Tabs, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '../../../../core';
import { useCorrecting } from '../../../../shared/correcting';
import { useForm, useLoad, usePages, useSaving } from '../../../../shared/data';
import { Form, fullDay, fullTime, Loaded, NewestFirst } from '../../../../shared/parts';
import { StateOf, took } from '../run';

type Job = Schemas['Job'];

export function Job({ name }: { name: string }) {
  const jobs = useLoad('jobs', (signal) => core.GET('/jobs', { signal }));
  const correcting = useCorrecting();
  const [open, setOpen] = useState<number>();
  return (
    <Loaded from={jobs}>{(list) => {
      const job = list.items.find((j) => j.job === name);
      const crumb = <Link href="/administration/jobs">Jobs</Link>;
      if (!job) return <><PageHead title="Job" crumb={crumb} /><Note tone="bad">This job does not exist.</Note></>;
      return (
        <>
          <PageHead title={job.name} crumb={crumb} />
          <Tabs label={job.name} open={open ?? (correcting?.action === 'jobs.job.save' ? 1 : 0)} onOpen={setOpen} items={[
            { name: 'Details', content: (
              <Card title="Plan">
                <Details items={[['Runs', `Every day at ${job.runs_at}, time of the head office`], ['Active', job.active ? 'Yes' : 'No'], ['Next run', job.next_run ? fullTime(job.next_run) : job.active ? 'Runs now' : 'None'], ['Steps', job.steps.map((s) => s.text).join('. ')]]} />
              </Card>
            ) },
            { name: 'Edit', content: <Edit key={job.version} job={job} done={jobs.again} /> },
            { name: 'Runs', content: <Runs job={name} /> },
          ]} />
        </>
      );
    }}</Loaded>
  );
}

function Edit({ job, done }: { job: Job; done: () => void }) {
  const { f, set } = useForm({ runs_at: job.runs_at, active: job.active }, 'jobs.job.save');
  const saving = useSaving('jobs.job.save');
  const night = job.job === 'day_end';
  return (
    <Form right="jobs.job.save" title="Plan" saving={saving} fields={['runs_at', 'active']} onSave={async () => {
      const body = { ...f, version: job.version };
      if (await saving.save(body, (header) => core.PUT('/jobs/{job}', { params: { path: { job: job.job }, header }, body }))) done();
    }}>
      <Fields>
        <TextField label="Runs at" type="time" required value={f.runs_at} onChange={(e) => set('runs_at', e.target.value)} problem={saving.at('runs_at')} hint={night ? 'Between 00:00 and 05:59, when the day is over' : 'Time of the head office'} />
      </Fields>
      {!night && <CheckField label="Active" checked={f.active} onChange={(e) => set('active', e.target.checked)} />}
    </Form>
  );
}

function Runs({ job }: { job: string }) {
  const pages = usePages(job);
  const list = useLoad(`runs ${job} ${pages.cursor}`, (signal) => core.GET('/jobs/{job}/runs', { params: { path: { job }, query: { cursor: pages.cursor } }, signal }));
  return (
    <>
      <Table label="Runs" rows={list.data?.items} rowKey={(r) => r.id} problem={list.problem?.text} empty="It never ran." columns={[
        { name: 'Business date', cell: (r) => <Link href={`/administration/jobs/${job}/${r.id}`}>{fullDay(r.business_date)}</Link> },
        { name: 'Started', cell: (r) => fullTime(r.started_at) },
        { name: 'Time needed', cell: (r) => took(r.started_at, r.ended_at) },
        { name: 'By', cell: (r) => (r.by_hand ? 'Hand' : 'Itself') },
        { name: 'Result', cell: (r) => <><StateOf state={r.state} troubles={r.troubles} />{r.error && <span className="soft">{r.error}</span>}</> },
      ]} />
      {list.data && <NewestFirst pages={pages} next={list.data.next} />}
    </>
  );
}
