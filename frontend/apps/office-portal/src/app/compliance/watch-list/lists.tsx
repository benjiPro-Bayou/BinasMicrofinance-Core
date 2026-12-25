'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, CheckField, Chip, Fields, Note, SelectField, Table, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { useForm, useSaving, type useLoad } from '@binas/staff-web/data';
import { Can } from '@binas/staff-web/me';
import { newId } from '@binas/staff-web/new-id';
import { Form, fullTime, Loaded } from '@binas/staff-web/parts';
import { count, home, listKinds, type List } from './words';

const right = 'watch.list.save';
export const OfList = ({ list: l }: { list: List }) => (l.waits ? <Chip tone="wait">A change waits</Chip> : l.status === 'active' ? <Chip tone="good">In use</Chip> : <Chip tone="off">Closed</Chip>);

export function Lists({ from }: { from: ReturnType<typeof useLoad<Schemas['WatchLists']>> }) {
  const [fresh, setFresh] = useState(false);
  return (
    <Loaded from={from}>{({ items, rules }) => (
      <>
        <Table label="Lists" rows={items} rowKey={(l) => l.id} empty="No list yet." columns={[
          { name: 'List', cell: (l) => <Link href={`${home}/lists/${l.id}`}>{l.name}</Link> },
          { name: 'Kind', cell: (l) => listKinds[l.kind][0] },
          { name: 'Names', right: true, cell: (l) => count(l.names) },
          { name: 'Loaded', cell: (l) => (l.loaded_at ? fullTime(l.loaded_at) : 'Not yet') },
          { name: 'Needed for new clients', cell: (l) => (l.needed ? 'Yes' : 'No') },
          { name: 'Status', cell: (l) => <OfList list={l} /> },
        ]} />
        {fresh ? <EditList cancel={() => setFresh(false)} done={() => { setFresh(false); from.again(); }} /> : <Can make={right}><div className="row"><Button onClick={() => setFresh(true)}>New list</Button></div></Can>}
        <Alike key={rules.version} rules={rules} done={from.again} />
      </>
    )}</Loaded>
  );
}

export function EditList({ list, done, cancel }: { list?: List; done: () => void; cancel: () => void }) {
  const [id] = useState(() => list?.id ?? newId());
  const { f, set } = useForm({ name: list?.name ?? '', kind: list?.kind ?? ('own' as const), needed: list?.needed ?? false, status: list?.status ?? ('active' as const) }, right, '/watch-lists/');
  const saving = useSaving(undefined, '/watch-lists/');
  return (
    <Form right={right} title={list ? 'Change the list' : 'New list'} saving={saving} fields={['name', 'kind']} onCancel={cancel} onSave={async () => {
      const body = { ...f, version: list?.version ?? 0 };
      if (await saving.save({ id, ...body }, (header) => core.PUT('/watch-lists/{id}', { params: { path: { id }, header }, body }))) done();
    }}>
      <Fields>
        <TextField label="Name" required maxLength={80} value={f.name} onChange={(e) => set('name', e.target.value)} problem={saving.at('name')} />
        <SelectField label="Kind" value={f.kind} onChange={(e) => set('kind', e.target.value as List['kind'])} problem={saving.at('kind')} hint={listKinds[f.kind][1]} options={Object.entries(listKinds).map(([value, [name]]) => ({ value, name }))} />
        <SelectField label="Status" value={f.status} onChange={(e) => set('status', e.target.value as List['status'])} options={[{ value: 'active', name: 'In use' }, { value: 'closed', name: 'Closed' }]} hint="Nobody is compared with a closed list" />
      </Fields>
      <CheckField label="No client becomes active while this list has no names" checked={f.needed} onChange={(e) => set('needed', e.target.checked)} />
    </Form>
  );
}

function Alike({ rules, done }: { rules: Schemas['WatchRules']; done: () => void }) {
  const { f, set } = useForm({ least: rules.least }, right, '/watch-rules');
  const saving = useSaving(undefined, '/watch-rules');
  return (
    <Form right={right} title="When two names are alike" saving={saving} fields={['least']} onSave={async () => {
      const body = { least: f.least, version: rules.version };
      if (await saving.save(body, (header) => core.PUT('/watch-rules', { params: { header }, body }))) done();
    }}>
      <Fields><TextField label="Alike from" required inputMode="numeric" value={Number.isNaN(f.least) ? '' : String(f.least)} onChange={(e) => set('least', Number.parseInt(e.target.value.replace(/\D/g, ''), 10))} problem={saving.at('least')} hint="Percent, 70 to 100. A smaller number finds more names, and more of them are somebody else" /></Fields>
      <Note>All clients are compared again when this changes.</Note>
    </Form>
  );
}
