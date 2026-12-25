'use client';

import Link from 'next/link';
import { useEffect, useState } from 'react';
import { Button, Chip, Note, SearchBox, Table, Tools, type Tone } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount } from './amounts';
import { core } from './core';
import { useCalm, useLoad, usePages } from './data';
import { fullTime, NewestFirst } from './parts';
import { problemOf, type Problem } from './problems';
import { factOf, keepBlob } from './reports';

type Kept = Schemas['KeptReport'];
type Schedule = Schemas['ReportSchedule'];

export const keptStates: Record<Schemas['KeptState'], [string, Tone]> = {
  waiting: ['Waiting', 'wait'], running: ['Being made', 'wait'], ready: ['Ready', 'good'], failed: ['Failed', 'bad'], stopped: ['Not made', 'off'], removed: ['Removed', 'off'],
};
export const forms: Record<Schemas['ReportForm'], string> = { screen: 'To read in the portal', excel: 'Excel file', csv: 'CSV file' };
export const weekdays = ['Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday', 'Sunday'];

export const State = ({ of }: { of: Schemas['KeptState'] }) => <Chip tone={keptStates[of][1]}>{keptStates[of][0]}</Chip>;

export function whenOf(s: Pick<Schedule, 'every' | 'weekday' | 'month_day' | 'at'>) {
  if (s.every === 'week') return `Every ${weekdays[(s.weekday ?? 1) - 1]}, ${s.at}`;
  return s.every === 'month' ? `Day ${s.month_day} of the month, ${s.at}` : `Every day, ${s.at}`;
}

/** What the last sending came to. */
export function LastSent({ of }: { of?: Schemas['ReportSending'] }) {
  if (!of) return <span className="soft">Not yet</span>;
  const [tone, text]: [Tone, string] = of.failed ? ['bad', `${of.failed} failed`] : of.open ? ['wait', `${of.open} waiting`] : of.ready ? ['good', `${of.ready} sent`] : ['off', 'For nobody'];
  return <>{fullTime(of.due_at)} <Chip tone={tone}>{text}</Chip></>;
}

/** The reports that were made for this person, by time or in the background. */
export function KeptReports({ at }: { at: string }) {
  const [search, setSearch] = useState('');
  const [problem, setProblem] = useState<Problem>();
  const [busy, setBusy] = useState('');
  const query = { search: useCalm(search) || undefined, limit: 20 };
  const key = JSON.stringify(query);
  const pages = usePages(key);
  const list = useLoad(`kept ${key} ${pages.cursor}`, (signal) => core.GET('/kept-reports', { params: { query: { ...query, cursor: pages.cursor } }, signal }));
  const { again } = list;
  const open = list.data?.items.some((k) => k.state === 'waiting' || k.state === 'running');
  useEffect(() => {
    if (!open) return;
    const every = setInterval(again, 4000);
    return () => clearInterval(every);
  }, [open, again]);
  const take = async (k: Kept) => {
    setBusy(k.id);
    setProblem(undefined);
    try {
      const { data, error } = await core.GET('/kept-reports/{id}/file', { params: { path: { id: k.id } }, parseAs: 'blob' });
      if (data) keepBlob(data as unknown as Blob, k.file ?? 'report'); else setProblem(problemOf(error));
    } catch { setProblem(problemOf({})); }
    setBusy('');
  };
  return (
    <>
      <Tools><SearchBox label="Report name" value={search} onChange={setSearch} /></Tools>
      {problem && <Note tone="bad">{problem.text}</Note>}
      <Table label="Made for me" rows={list.data?.items} rowKey={(k) => k.id} problem={list.problem?.text} empty="Nothing was made for you yet." columns={[
        { name: 'Report', cell: (k) => <>{k.report}{k.number !== undefined && <span className="soft"> RP-{k.number}</span>}</> },
        { name: 'Choices', cell: (k) => k.choices.map(factOf).join(', ') },
        { name: 'Why', cell: (k) => (k.by_time ? 'Sent by time' : 'You asked for it') },
        { name: 'Time', cell: (k) => fullTime(k.ready_at ?? k.asked_at) },
        { name: 'State', cell: (k) => <><State of={k.state} />{k.problem && k.state !== 'ready' && <span className="soft"> {k.problem}</span>}</> },
        { name: 'Rows', right: true, cell: (k) => (k.rows === undefined ? '' : amount(String(k.rows))) },
        { name: '', cell: (k) => k.state !== 'ready' ? null : k.form === 'screen' ? <Link href={`${at}/kept/${k.id}`}>Open</Link>
          : <Button aria-label={`Take the file ${k.file}`} disabled={!!busy} onClick={() => void take(k)}>{k.form === 'excel' ? 'Excel' : 'CSV'}</Button> },
      ]} />
      {list.data && <NewestFirst pages={pages} next={list.data.next} />}
      <Note>Only you see this list. A report stays here for 400 days. Each time that you open one is written down.</Note>
    </>
  );
}

/** The reports that go to people by time. */
export function Sendings({ at }: { at: string }) {
  const [search, setSearch] = useState('');
  const query = { search: useCalm(search) || undefined, limit: 20 };
  const key = JSON.stringify(query);
  const pages = usePages(key);
  const list = useLoad(`by time ${key} ${pages.cursor}`, (signal) => core.GET('/report-schedules', { params: { query: { ...query, cursor: pages.cursor } }, signal }));
  return (
    <>
      <Tools><SearchBox label="Report name" value={search} onChange={setSearch} /></Tools>
      <Table label="Sent by time" rows={list.data?.items} rowKey={(s) => s.id} problem={list.problem?.text} empty="No report is sent by time yet." columns={[
        { name: 'Report', cell: (s) => <Link href={`${at}/by-time/${s.id}`}>{s.report.name}</Link> },
        { name: 'Offices', cell: (s) => s.office?.name ?? 'Those of each person' },
        { name: 'Sent to', cell: (s) => [...s.roles, ...s.people].map((x) => x.name).join(', ') },
        { name: 'When', cell: (s) => whenOf(s) },
        { name: 'Next', cell: (s) => (s.next_at ? fullTime(s.next_at) : '') },
        { name: 'Last sent', cell: (s) => <LastSent of={s.last} /> },
        { name: 'Status', cell: (s) => <Chip tone={s.status === 'active' ? 'good' : 'off'}>{s.status === 'active' ? 'Active' : 'Off'}</Chip> },
      ]} />
      {list.data && <NewestFirst pages={pages} next={list.data.next} />}
      <Note>Each person sees only their own offices. The report stays in the portal, and a message says that it is ready. After three tries that fail, the administrators hear it.</Note>
    </>
  );
}
