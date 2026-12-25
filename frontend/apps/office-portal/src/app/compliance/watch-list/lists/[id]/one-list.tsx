'use client';

import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useState } from 'react';
import { Button, Card, Chip, Details, Fields, Note, PageHead, Table, TextField } from '@binas/ui-web';
import { core } from '@binas/staff-web/core';
import { corrected } from '@binas/staff-web/correcting';
import { useLoad } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { fullTime, Loaded, SentForApproval } from '@binas/staff-web/parts';
import { problemOf, type Problem } from '@binas/staff-web/problems';
import { EditList, OfList } from '../../lists';
import { count, home, listKinds, loadStates, type List } from '../../words';

export function OneList({ id }: { id: string }) {
  const lists = useLoad('watch lists', (signal) => core.GET('/watch-lists', { signal }));
  return (
    <Loaded from={lists}>{({ items }) => {
      const list = items.find((l) => l.id === id);
      return list ? <Known key={list.version} list={list} again={lists.again} /> : <><PageHead title="Watch list" crumb={<Crumb />} /><Note tone="bad">This list does not exist.</Note></>;
    }}</Loaded>
  );
}
const Crumb = () => <Link href={`${home}?tab=lists`}>Watch list</Link>;

function Known({ list, again }: { list: List; again: () => void }) {
  const right = 'watch.list.save';
  const { makes } = useRights();
  const [edit, setEdit] = useState(() => corrected(right, list.id) !== undefined);
  return (
    <>
      <PageHead title={list.name} crumb={<Crumb />}><OfList list={list} />{makes(right) && !edit && <Button onClick={() => setEdit(true)}>Change the list</Button>}</PageHead>
      {list.waits && <Note tone="wait"><SentForApproval of={list.waits} /></Note>}
      {edit ? <EditList list={list} cancel={() => setEdit(false)} done={() => { setEdit(false); again(); }} /> : (
        <Card><Details items={[
          ['Kind', listKinds[list.kind][0]], ['What it means', listKinds[list.kind][1]], ['Names', count(list.names)], ['Loaded', list.loaded_at ? fullTime(list.loaded_at) : 'Not yet'],
          ['Needed', list.needed ? 'No client becomes active while it has no names' : 'Clients become active also without it'],
        ]} /></Card>
      )}
      {list.status === 'active' && makes('watch.names.use') && <Upload id={list.id} />}
      <Files id={list.id} />
    </>
  );
}

function Upload({ id }: { id: string }) {
  const router = useRouter();
  const [file, setFile] = useState<File>();
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<Problem>();
  const send = async () => {
    if (!file) return setProblem({ code: 'field_missing', text: 'Choose a file.' });
    setBusy(true);
    setProblem(undefined);
    try {
      const { data, error } = await core.POST('/watch-lists/{id}/files', {
        params: { path: { id }, query: { name: file.name } }, headers: { 'Content-Type': 'application/octet-stream' }, body: file as unknown as string, bodySerializer: () => file,
      });
      if (data) return router.push(`${home}/files/${data.id}`);
      setProblem(problemOf(error));
    } catch { setProblem(problemOf({})); }
    setBusy(false);
  };
  return (
    <form noValidate onSubmit={(e) => { e.preventDefault(); if (!busy) void send(); }}>
      <Card title="Load the names from a file">
        <Fields><TextField label="XML, Excel or CSV file" type="file" required accept=".xml,.xlsx,.csv" problem={problem?.text} onChange={(e) => { setFile(e.target.files?.[0]); setProblem(undefined); }} /></Fields>
        <div className="row"><Button look="main" type="submit" disabled={busy}>{busy ? 'Reading the file' : 'Read the file'}</Button></div>
        <Note>Take the whole list each time, not only what is new. The XML file of the United Nations is read as it is. A table needs the column Name; the columns Number, Other names, Kind, Born, Country and Note help. Nothing is used before you have seen what changes and a second person agrees.</Note>
      </Card>
    </form>
  );
}

function Files({ id }: { id: string }) {
  const loads = useLoad(`loads ${id}`, (signal) => core.GET('/watch-lists/{id}/loads', { params: { path: { id } }, signal }));
  return (
    <Table label="Files of this list" rows={loads.data?.items} rowKey={(l) => l.id} problem={loads.problem?.text} empty="No file was read yet." columns={[
      { name: 'File', cell: (l) => <Link href={`${home}/files/${l.id}`}>{l.file_name}</Link> },
      { name: 'Read', cell: (l) => fullTime(l.at) },
      { name: 'By', cell: (l) => l.by },
      { name: 'Names', right: true, cell: (l) => count(l.names) },
      { name: 'New', right: true, cell: (l) => count(l.added) },
      { name: 'Changed', right: true, cell: (l) => count(l.changed) },
      { name: 'Taken off', right: true, cell: (l) => count(l.removed) },
      { name: 'Status', cell: (l) => (l.waits ? <Chip tone="wait">Waits for the second person</Chip> : <Chip tone={loadStates[l.state][1]}>{loadStates[l.state][0]}</Chip>) },
    ]} />
  );
}
