'use client';

import Link from 'next/link';
import { Chip, Details, Fields, Figures, Note, PageHead, Table, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '../../../../core';
import { amount, typed } from '../../../../shared/amounts';
import { useForm, useLoad, useSaving } from '../../../../shared/data';
import { Form, fullTime, Loaded, SentForApproval } from '../../../../shared/parts';
import { useWatch } from '../../jobs/run';
import { count, counted, home, ResultLink, StateOf, useKinds, works, type File } from './files';

type Kind = Schemas['ImportKind'];

export function OneFile({ id }: { id: string }) {
  const kinds = useKinds();
  const file = useLoad(`import ${id}`, (signal) => core.GET('/imports/{id}', { params: { path: { id } }, signal }));
  useWatch(works(file.data?.file) || file.data?.file.waits !== undefined, file.again);
  return (
    <Loaded from={file}>{({ file: f, wrong }) => {
      const kind = kinds.data?.items.find((k) => k.kind === f.kind);
      return (
        <>
          <PageHead title={f.name} crumb={<Link href={`${home}/${f.kind}`}>{kind?.name ?? 'Bulk import'}</Link>}><StateOf file={f} /></PageHead>
          <Figures items={[
            { name: 'Rows', value: count(f.rows), note: f.records === f.rows ? undefined : counted(f.records, 'record') },
            { name: 'Good', value: count(f.good) },
            { name: 'Errors', value: count(f.wrong) },
            { name: 'Added', value: count(f.added) },
          ]} />
          <Said file={f} />
          {(f.state === 'tried' && !f.waits && f.good > 0 && kind) ? <Load key={f.id} file={f} kind={kind} done={file.again} /> : <Compared file={f} />}
          {f.wrong > 0 && (
            <>
              <h2>Rows with an error</h2>
              <Table label="Rows with an error" rows={wrong} rowKey={(w) => String(w.row)} empty="Not kept any more." columns={[
                { name: 'Row', cell: (w) => count(w.row) },
                { name: 'Column', cell: (w) => w.column },
                { name: 'Reason', cell: (w) => w.reason.charAt(0).toUpperCase() + w.reason.slice(1) },
              ]} />
              {wrong.length < f.wrong && wrong.length > 0 && <p className="soft">The first {wrong.length} of {count(f.wrong)}. The result file has all.</p>}
            </>
          )}
          <div className="row">
            {!works(f) && <ResultLink file={f}>Download result</ResultLink>}
            {!works(f) && f.wrong > 0 && <ResultLink file={f} wrong>Only the rows with an error</ResultLink>}
          </div>
          <Details items={[['Uploaded', `${fullTime(f.uploaded_at)} by ${f.by.name}`], ...(f.ignored.length ? [['Columns that nothing uses', f.ignored.join(', ')] as [string, string]] : [])]} />
        </>
      );
    }}</Loaded>
  );
}

function Said({ file: f }: { file: File }) {
  if (f.error) return <Note tone="bad">{f.state === 'failed' ? `This file stopped: ${f.error}. Upload it again.` : 'The server had trouble with this file and tries again by itself. What is added stays added.'}</Note>;
  if (f.waits) return <Note tone="good"><SentForApproval of={f.waits} /></Note>;
  switch (f.state) {
    case 'trying': return <Note>Every row is tried and taken back again. You can leave this page; the work goes on.</Note>;
    case 'loading': return <Note>The good rows are added. You can leave this page; the work goes on.</Note>;
    case 'tried': return f.good === 0 ? <Note tone="bad">No row can be added. Correct the file and upload it again.</Note> : null;
    case 'done': return f.wrong > 0 ? <Note tone="wait">The good rows are added. Correct the others in the file with only these rows, and upload that one.</Note> : <Note tone="good">Every row is added.</Note>;
  }
  return null;
}

/** The old system, the file and this system beside each other. */
function Compared({ file: f }: { file: File }) {
  if (f.state !== 'done' && f.state !== 'loading' && !f.waits) return null;
  const fits = (s: Schemas['ImportSum']) => s.old === s.file && s.file === s.loaded;
  return (
    <>
      <h2>Comparison</h2>
      <Table label="Comparison" rows={f.sums} rowKey={(s) => s.name} columns={[
        { name: '', cell: (s) => s.name },
        { name: 'Old system', right: true, cell: (s) => (s.old ? amount(s.old) : '') },
        { name: 'File', right: true, cell: (s) => amount(s.file) },
        { name: 'Here', right: true, cell: (s) => (s.loaded ? amount(s.loaded) : '') },
        { name: 'Result', cell: (s) => (f.state === 'done' ? fits(s) ? <Chip tone="good">Equal</Chip> : <Chip tone="bad">Not equal</Chip> : s.old && s.old !== s.file ? <Chip tone="bad">Not equal</Chip> : null) },
      ]} />
    </>
  );
}

function Load({ file: f, kind, done }: { file: File; kind: Kind; done: () => void }) {
  const right = kind.money ? 'imports.money.book' : 'imports.file.load';
  const { f: form, set } = useForm<Schemas['ImportLoad']>({ old: f.sums.map((s) => ({ name: s.name, value: '' })) }, right);
  const saving = useSaving(right);
  const of = (name: string) => form.old.find((o) => o.name === name)?.value ?? '';
  const differs = f.sums.filter((s) => of(s.name) && typed(of(s.name)).replace(/(\.\d*?)0+$/, '$1').replace(/\.$/, '') !== s.file);
  return (
    <Form right={right} title={f.wrong > 0 ? 'Add the good rows' : 'Add the rows'} saving={saving} fields={f.sums.map((s) => `old.${s.name}`)} onSave={async () => {
      const body = { old: f.sums.map((s) => ({ name: s.name, value: typed(of(s.name)) })) };
      const send = kind.money ? '/imports/{id}/booking' as const : '/imports/{id}/load' as const;
      await saving.save({ ...body, id: f.id }, (header) => core.POST(send, { params: { path: { id: f.id }, header }, body }));
      done(); // the file says now that it waits
    }}>
      <p>Write what the old system says. The second person sees it beside the file, and at the end everything is read here again and compared.</p>
      <Fields>
        {f.sums.map((s) => (
          <TextField key={s.name} label={`${s.name} in the old system`} required inputMode="decimal" value={of(s.name)} hint={`The file says ${amount(s.file)}`} problem={saving.at(`old.${s.name}`)}
            onChange={(e) => set('old', f.sums.map((x) => ({ name: x.name, value: x.name === s.name ? e.target.value : of(x.name) })))} />
        ))}
      </Fields>
      {differs.length > 0 && <Note tone="wait">The file and the old system are not equal. You can go on, but look at it first.</Note>}
      {f.wrong > 0 && <Note tone="wait">{counted(f.wrong, 'row')} with an error {f.wrong === 1 ? 'is' : 'are'} left out and can follow in another file.</Note>}
    </Form>
  );
}
