'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, CheckField, Chip, Fields, PageHead, SelectField, Table, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '../../../../core';
import { useForm, useLoad, useSaving } from '../../../../shared/data';
import { reasonText } from '../../../../shared/messages';
import { newId } from '../../../../shared/new-id';
import { Form, fullTime } from '../../../../shared/parts';
import { Can } from '../../../../shared/me';

type Hook = Schemas['Hook'];

export function Hooks() {
  const [edit, setEdit] = useState<Hook | 'new'>();
  const list = useLoad('hooks', (signal) => core.GET('/hooks', { signal }));
  const events = list.data?.events ?? [];
  return (
    <>
      <PageHead title="Hooks" crumb="All system"><Can make="messages.hook.save"><Button look="main" disabled={!list.data} onClick={() => setEdit('new')}>New hook</Button></Can></PageHead>
      <p>A hook tells another system that something happened here. It sends the event and the number of the record, never names or amounts.</p>
      {edit && <Edit key={edit === 'new' ? 'new' : edit.id} hook={edit === 'new' ? undefined : edit} events={events} cancel={() => setEdit(undefined)} done={() => { setEdit(undefined); list.again(); }} />}
      <Table label="Hooks" rows={list.data?.items} rowKey={(h) => h.id} problem={list.problem?.text} empty="No hook yet." columns={[
        { name: 'Hook', cell: (h) => h.name },
        { name: 'Address', cell: (h) => h.address },
        { name: 'Events', cell: (h) => h.events.map((e) => events.find((x) => x.type === e)?.text ?? e).join(', ') },
        { name: 'State', cell: (h) => (
          <>
            {!h.active ? <Chip tone="off">Inactive</Chip> : h.failing_since ? <Chip tone="bad">Failing</Chip> : <Chip tone="good">Active</Chip>}
            {h.active && h.failing_since && <> {h.problem && reasonText(h.problem)}, since {fullTime(h.failing_since)}</>}
          </>
        ) },
        { name: 'Last sent', cell: (h) => h.last_good && fullTime(h.last_good) },
        { name: '', cell: (h) => <button type="button" className="text-button" aria-label={`Edit ${h.name}`} onClick={() => setEdit(h)}>Edit</button> },
      ]} />
    </>
  );
}

function Edit({ hook, events, done, cancel }: { hook?: Hook; events: Schemas['EventType'][]; done: () => void; cancel: () => void }) {
  const [id] = useState(() => hook?.id ?? newId());
  const { f, set } = useForm({ name: hook?.name ?? '', address: hook?.address ?? '', active: hook?.active ?? true, events: hook?.events ?? [] }, 'messages.hook.save');
  const saving = useSaving();
  const turn = (type: string, on: boolean) => set('events', on ? [...f.events, type] : f.events.filter((e) => e !== type));
  return (
    <Form right="messages.hook.save" title={hook ? 'Edit the hook' : 'New hook'} saving={saving} fields={['name', 'address', 'events']} onCancel={cancel} onSave={async () => {
      const body = { ...f, version: hook?.version ?? 0 };
      if (await saving.save({ id, ...body }, (header) => core.PUT('/hooks/{id}', { params: { path: { id }, header }, body }))) done();
    }}>
      <Fields>
        <TextField label="Name" required maxLength={80} value={f.name} onChange={(e) => set('name', e.target.value)} problem={saving.at('name')} />
        <TextField label="Address" type="url" required maxLength={300} value={f.address} onChange={(e) => set('address', e.target.value)} problem={saving.at('address')} hint="Starts with https://" />
        <SelectField label="Status" value={f.active ? 'active' : 'inactive'} onChange={(e) => set('active', e.target.value === 'active')} options={[{ value: 'active', name: 'Active' }, { value: 'inactive', name: 'Inactive' }]} />
      </Fields>
      <fieldset className="stack">
        <legend className="field-name">Events</legend>
        <div className="choices">{events.map((e) => <CheckField key={e.type} label={e.text} checked={f.events.includes(e.type)} onChange={(x) => turn(e.type, x.target.checked)} />)}</div>
        {saving.at('events') && <span className="field-problem" role="alert">{saving.at('events')}</span>}
      </fieldset>
      <p>{hook ? <>The key for its signature is in the <Link href={`/administration/secrets-vault/hook-${hook.id}`}>secrets vault</Link>.</> : 'Its messages are signed. After saving, put the key for the signature into the secrets vault; nothing is sent before it is there.'}</p>
    </Form>
  );
}
