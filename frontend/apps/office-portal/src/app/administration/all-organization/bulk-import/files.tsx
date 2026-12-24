'use client';

import Link from 'next/link';
import { Chip, Table, type Column, type Tone } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '../../../../core';
import { useLoad, usePages } from '../../../../shared/data';
import { useMe } from '../../../../shared/me';
import { fullTime, NewestFirst } from '../../../../shared/parts';
import { useWatch } from '../../jobs/run';

export type File = Schemas['Import'];

export const home = '/administration/all-organization/bulk-import';
export const useKinds = () => useLoad('import kinds', (signal) => core.GET('/import-kinds', { signal }));
export const count = (n: number) => n.toLocaleString('en-US');
export const counted = (n: number, thing: string) => `${count(n)} ${thing}${n === 1 ? '' : 's'}`;

/** The work goes on without anybody, so the page looks again. */
export const works = (f?: File) => f?.state === 'trying' || f?.state === 'loading';

const states: Record<File['state'], [string, Tone]> = { trying: ['Trial runs', 'wait'], tried: ['Tried, nothing added yet', 'info'], loading: ['Adding rows', 'wait'], done: ['Completed', 'good'], failed: ['Stopped', 'bad'] };
export const StateOf = ({ file }: { file: File }) => file.waits ? <Chip tone="wait">Waits for the second person</Chip> : <Chip tone={states[file.state][1]}>{states[file.state][0]}</Chip>;

/** A link and not a script, so a large file goes to the disk and not through the memory of the page. */
export function ResultLink({ file, wrong, children }: { file: File; wrong?: boolean; children: string }) {
  const { me } = useMe();
  if (!file.rows_kept || (file.by.id !== me?.id && !me?.exports)) return null;
  return <a className="button" download href={`/v1/imports/${file.id}/result${wrong ? '?only_wrong=true' : ''}`}>{children}</a>;
}

/** Files that were uploaded, of one kind or of all. */
export function Files({ kind, names, again }: { kind?: string; names?: Record<string, string>; again?: number }) {
  const pages = usePages(`${kind}${again}`);
  const list = useLoad(`imports ${kind} ${again} ${pages.cursor}`, (signal) => core.GET('/imports', { params: { query: { kind, cursor: pages.cursor, limit: 10 } }, signal }));
  useWatch(list.data?.items.some(works) ?? false, list.again);
  const columns: Column<File>[] = [
    { name: 'File', cell: (f) => <Link href={`${home}/files/${f.id}`}>{f.name}</Link> },
    ...(names ? [{ name: 'Holds', cell: (f: File) => names[f.kind] ?? f.kind }] : []),
    { name: 'Uploaded', cell: (f) => fullTime(f.uploaded_at) },
    { name: 'By', cell: (f) => f.by.name },
    { name: 'Rows', right: true, cell: (f) => count(f.rows) },
    { name: 'Added', right: true, cell: (f) => count(f.added) },
    { name: 'Errors', right: true, cell: (f) => count(f.wrong) },
    { name: 'Status', cell: (f) => <StateOf file={f} /> },
  ];
  return (
    <>
      <Table label="Uploaded files" rows={list.data?.items} rowKey={(f) => f.id} problem={list.problem?.text} empty="No file was uploaded yet." columns={columns} />
      {list.data && (list.data.next || pages.previous) && <NewestFirst pages={pages} next={list.data.next} />}
    </>
  );
}
