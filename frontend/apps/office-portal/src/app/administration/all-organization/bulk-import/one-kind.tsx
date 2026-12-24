'use client';

import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useState } from 'react';
import { Button, Card, Fields, Note, PageHead, Table, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '../../../../core';
import { Loaded } from '../../../../shared/parts';
import { problemOf, type Problem } from '../../../../shared/problems';
import { keep } from '../../../../shared/reports';
import { count, Files, home, useKinds } from './files';

type Kind = Schemas['ImportKind'];
const types: Record<Schemas['ImportColumnType'], string> = { text: 'Text', date: 'Day, such as 2026-12-24', number: 'Number', yes_no: 'Yes or no', choice: 'One of the list' };

export function OneKind({ kind }: { kind: string }) {
  const kinds = useKinds();
  const crumb = <Link href={home}>Bulk import</Link>;
  return (
    <Loaded from={kinds}>{({ items }) => {
      const k = items.find((x) => x.kind === kind);
      if (!k) return <><PageHead title="Bulk import" crumb={crumb} /><Note tone="bad">This kind of file does not exist.</Note></>;
      return (
        <>
          <PageHead title={`Import: ${k.name.toLowerCase()}`} crumb={crumb} />
          <Template of={k} />
          {k.may ? <Upload of={k} /> : <Note>You can look at the files, but your role does not add these records for all offices.</Note>}
          <Files kind={k.kind} />
        </>
      );
    }}</Loaded>
  );
}

function Template({ of: k }: { of: Kind }) {
  const [problem, setProblem] = useState<Problem>();
  const take = async (form: Schemas['FileForm']) => {
    setProblem(undefined);
    try {
      const { data, error } = await core.GET('/import-kinds/{kind}/template', { params: { path: { kind: k.kind }, query: { form } } });
      if (data) keep(data); else setProblem(problemOf(error));
    } catch { setProblem(problemOf({})); }
  };
  return (
    <Card title="1. Get the template">
      <p>
        One row for each record, below the headings. The order of the columns is free.
        {k.grouped && ` Rows with the same ${k.key.join(' and ').toLowerCase()} belong together: their debit and credit must be equal.`}
      </p>
      <details>
        <summary>What goes into the {k.columns.length} columns</summary>
        <Table label="Columns" rows={k.columns} rowKey={(c) => c.name} columns={[
          { name: 'Heading', cell: (c) => c.name },
          { name: 'Needed', cell: (c) => (c.required ? 'Always' : '') },
          { name: 'Content', cell: (c) => <>{c.choices.length ? c.choices.join(', ') : types[c.type]}{c.hint && <div className="soft">{c.hint}</div>}</> },
        ]} />
      </details>
      {problem && <Note tone="bad">{problem.text}</Note>}
      <div className="row"><Button onClick={() => void take('excel')}>Download template</Button><Button onClick={() => void take('csv')}>Template as CSV</Button></div>
    </Card>
  );
}

function Upload({ of: k }: { of: Kind }) {
  const router = useRouter();
  const [file, setFile] = useState<globalThis.File>();
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<Problem>();
  const send = async () => {
    if (!file) return setProblem({ code: 'field_missing', text: 'Choose a file.' });
    if (file.size > 100_000_000) return setProblem({ code: 'file_large', text: 'This file is larger than 100 MB. Divide it.' });
    setBusy(true);
    setProblem(undefined);
    try {
      const { data, error } = await core.POST('/import-kinds/{kind}/files', {
        params: { path: { kind: k.kind }, query: { name: file.name } }, headers: { 'Content-Type': 'application/octet-stream' },
        body: file as unknown as string, bodySerializer: () => file,
      });
      if (data) return router.push(`${home}/files/${data.id}`);
      setProblem(problemOf(error));
    } catch { setProblem(problemOf({})); }
    setBusy(false);
  };
  return (
    <form noValidate onSubmit={(e) => { e.preventDefault(); if (!busy) void send(); }}>
      <Card title="2. Upload the filled file">
        <Fields><TextField label="Excel or CSV file" type="file" required accept=".xlsx,.csv" problem={problem?.text} onChange={(e) => { setFile(e.target.files?.[0]); setProblem(undefined); }} /></Fields>
        <div className="row"><Button look="main" type="submit" disabled={busy}>{busy ? 'Reading the file' : 'Upload'}</Button></div>
        <Note>
          One file can have up to {count(Math.min(k.rows_most, 100_000))} rows{k.rows_most > 100_000 && ` in Excel and ${count(k.rows_most)} in CSV`}. Uploading adds nothing: every row is tried first, and you see what is wrong.
        </Note>
      </Card>
    </form>
  );
}
