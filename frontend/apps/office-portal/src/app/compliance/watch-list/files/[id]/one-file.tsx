'use client';

import Link from 'next/link';
import { Chip, Figures, Note, PageHead, Table } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { useLoad, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { Form, fullTime, Loaded, SentForApproval } from '@binas/staff-web/parts';
import { born, count, from, home, loadStates, type Load } from '../../words';

const right = 'watch.names.use';
const changes: Record<Schemas['WatchDifference']['what'], [string, 'good' | 'wait' | 'bad']> = { added: ['New', 'good'], changed: ['Changed', 'wait'], removed: ['Taken off', 'bad'] };

export function OneFile({ id }: { id: string }) {
  const file = useLoad(id, (signal) => core.GET('/watch-loads/{id}', { params: { path: { id } }, signal }));
  return (
    <Loaded from={file}>{({ load: l, some }) => (
      <>
        <PageHead title={l.file_name} crumb={<><Link href={`${home}?tab=lists`}>Watch list</Link> / <Link href={`${home}/lists/${l.list.id}`}>{l.list.name}</Link></>}>
          <Chip tone={loadStates[l.state][1]}>{loadStates[l.state][0]}</Chip>
        </PageHead>
        <Figures items={[
          { name: 'Names in the file', value: count(l.names), note: l.skipped ? `${count(l.skipped)} rows without a name in Latin letters` : `Read ${fullTime(l.at)} by ${l.by}` },
          { name: 'New', value: count(l.added) }, { name: 'Changed', value: count(l.changed) }, { name: 'Taken off', value: count(l.removed) },
        ]} />
        <Use load={l} done={file.again} />
        <Table label="What changes" rows={some} rowKey={(d) => `${d.what} ${d.name.number} ${d.name.names[0]} ${born(d.name)}`} empty="This file changes nothing. It has the same names as the one in use." columns={[
          { name: 'Change', cell: (d) => <Chip tone={changes[d.what][1]}>{changes[d.what][0]}</Chip> },
          { name: 'Name', cell: (d) => <>{d.name.names[0]}{d.name.names.length > 1 && <div className="soft">Also {d.name.names.slice(1, 6).join(', ')}{d.name.names.length > 6 && ` and ${d.name.names.length - 6} more`}</div>}</> },
          { name: 'Number', cell: (d) => <span className="num">{d.name.number}</span> },
          { name: 'Born', cell: (d) => born(d.name) },
          { name: 'Country', cell: (d) => from(d.name) },
          { name: 'Note', cell: (d) => d.name.note },
        ]} />
        {l.added + l.changed + l.removed > some.length && <Note>These are the first {some.length} changes of {count(l.added + l.changed + l.removed)}.</Note>}
      </>
    )}</Loaded>
  );
}

function Use({ load: l, done }: { load: Load; done: () => void }) {
  const may = useRights().makes(right);
  const saving = useSaving();
  if (l.waits) return <Note tone="wait"><SentForApproval of={l.waits} /></Note>;
  if (l.state === 'old') return <Note tone="wait">Another file was used since this one was read, so the changes below are not right any more. <Link href={`${home}/lists/${l.list.id}`}>Read the file again.</Link></Note>;
  if (l.state !== 'ready' || !may) return null;
  return (
    <Form title="Use these names" right={right} saving={saving} fields={[]} onSave={async () => {
      if (await saving.save({ use: l.id }, (header) => core.POST('/watch-loads/{id}/use', { params: { path: { id: l.id }, header } }))) done();
    }}>
      {l.removed > 0 && l.removed * 5 > l.names && <Note tone="wait">This file takes many names off the list. Is it the whole list?</Note>}
      <Note>Names that are not in this file are taken off. When the second person agrees, all clients are compared with what is new.</Note>
    </Form>
  );
}
