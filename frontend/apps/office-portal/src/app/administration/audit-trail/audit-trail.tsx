'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, Chip, Fields, FindField, Note, PageHead, Pills, SearchBox, SelectField, Table, TextField, Tools, type Choice, type Tone } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '../../../core';
import { findOffices, useCalm, useLoad, usePages } from '../../../shared/data';
import { useMe } from '../../../shared/me';
import { fullTime } from '../../../shared/parts';
import { recordName, records } from '../../../shared/records';
import { problemOf, type Problem } from '../../../shared/problems';

type Kind = Schemas['TrailKind'];
export const kinds: Record<Kind, [string, Tone]> = { change: ['Changed', 'good'], look: ['Looked', 'info'], refused: ['Refused', 'bad'] };

export function AuditTrail() {
  const { me } = useMe();
  const [text, setText] = useState('');
  const [below, setBelow] = useState<Choice>();
  const [kind, setKind] = useState<Kind | 'all'>('all');
  const [record, setRecord] = useState('');
  const [from, setFrom] = useState('');
  const [until, setUntil] = useState('');
  const [problem, setProblem] = useState<Problem>();
  const [busy, setBusy] = useState(false);
  const search = useCalm(text);
  const query = { search, below: below?.id, kind: kind === 'all' ? undefined : kind, record: record || undefined, from: from || undefined, until: until || undefined };
  const key = JSON.stringify(query);
  const pages = usePages(key);
  const list = useLoad(`${key}${pages.cursor}`, (signal) => core.GET('/audit-trail', { params: { query: { ...query, limit: 25, cursor: pages.cursor } }, signal }));
  const save = async () => {
    setBusy(true);
    setProblem(undefined);
    try {
      const { data, error } = await core.GET('/audit-trail/export', { params: { query }, parseAs: 'blob' });
      if (!data) { setProblem(problemOf(error)); return; }
      const link = document.createElement('a');
      link.href = URL.createObjectURL(data as unknown as Blob);
      link.download = 'audit-trail.csv';
      link.click();
      URL.revokeObjectURL(link.href);
    } catch { setProblem(problemOf({})); } finally { setBusy(false); }
  };
  return (
    <>
      <PageHead title="Audit trail" crumb="Security">
        {me?.exports && 'audit.line.export' in me.rights && <Button disabled={busy} onClick={() => void save()}>{busy ? 'Making the file' : 'Export to CSV'}</Button>}
      </PageHead>
      <Pills label="Kind" value={kind} onChange={setKind} options={[{ value: 'all', name: 'All' }, ...(Object.keys(kinds) as Kind[]).map((k) => ({ value: k, name: kinds[k][0] }))]} />
      <Tools>
        <SearchBox label="User name or record number" value={text} onChange={setText} />
        <FindField hideLabel label="Office" placeholder="All offices" value={below} onChange={setBelow} find={findOffices} />
      </Tools>
      <Fields>
        <SelectField label="Record" value={record} onChange={(e) => setRecord(e.target.value)} options={[{ value: '', name: 'All records' }, ...Object.entries(records).map(([value, name]) => ({ value, name }))]} />
        <TextField label="From" type="date" value={from} onChange={(e) => setFrom(e.target.value)} />
        <TextField label="To" type="date" value={until} onChange={(e) => setUntil(e.target.value)} hint="Empty shows the last 7 days; at most 92 days at once" />
      </Fields>
      {problem && <Note tone="bad">{problem.text}</Note>}
      <Table label="Audit trail" rows={list.data?.items} rowKey={(l) => l.id} problem={list.problem?.text} empty="Nothing in these days fits." columns={[
        { name: 'Time', cell: (l) => <Link href={`/administration/audit-trail/${l.id}`}>{fullTime(l.at)}</Link> },
        { name: 'User', cell: (l) => l.by },
        { name: 'Action', cell: (l) => l.action_text },
        { name: 'Record', cell: (l) => <>{recordName(l.record)}{l.name && <><br /><span className="soft">{l.name}</span></>}</> },
        { name: 'Office', cell: (l) => l.office?.name ?? 'Whole institution' },
        { name: 'Kind', cell: (l) => <Chip tone={kinds[l.kind][1]}>{kinds[l.kind][0]}</Chip> },
      ]} />
      {list.data && (
        <div className="pager">
          <span>The newest first</span>
          <div className="row">
            <Button disabled={!pages.previous} onClick={pages.previous}>Previous</Button>
            <Button disabled={!list.data.next} onClick={pages.next(list.data.next)}>Next</Button>
          </div>
        </div>
      )}
    </>
  );
}
