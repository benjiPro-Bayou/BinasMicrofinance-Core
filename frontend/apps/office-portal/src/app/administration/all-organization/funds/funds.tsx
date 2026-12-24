'use client';

import { useState } from 'react';
import { Button, Chip, Fields, PageHead, SelectField, Table, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '../../../../core';
import { useForm, useLoad, useSaving } from '../../../../shared/data';
import { Form } from '../../../../shared/parts';
import { newId } from '../../../../shared/new-id';
import { Can } from '../../../../shared/me';

type Fund = Schemas['Fund'];

export function Funds() {
  const [edit, setEdit] = useState<Fund | 'new'>();
  const list = useLoad('funds', (signal) => core.GET('/funds', { signal }));
  return (
    <>
      <PageHead title="Funds" crumb="All organization"><Can make="organisation.fund.save"><Button look="main" onClick={() => setEdit('new')}>New fund</Button></Can></PageHead>
      {edit && <Edit key={edit === 'new' ? 'new' : edit.id} fund={edit === 'new' ? undefined : edit} cancel={() => setEdit(undefined)} done={() => { setEdit(undefined); list.again(); }} />}
      <Table label="Funds" rows={list.data?.items} rowKey={(f) => f.id} problem={list.problem?.text} empty="No fund yet. A fund says where the money for loans comes from." columns={[
        { name: 'Fund', cell: (f) => f.name },
        { name: 'Code', cell: (f) => f.external_id },
        { name: 'Status', cell: (f) => f.status === 'active' ? <Chip tone="good">Active</Chip> : <Chip tone="off">Inactive</Chip> },
        { name: '', cell: (f) => <button type="button" className="text-button" aria-label={`Edit ${f.name}`} onClick={() => setEdit(f)}>Edit</button> },
      ]} />
    </>
  );
}

function Edit({ fund, done, cancel }: { fund?: Fund; done: () => void; cancel: () => void }) {
  const [id] = useState(() => fund?.id ?? newId());
  const { f, set } = useForm({ name: fund?.name ?? '', external_id: fund?.external_id ?? '', status: fund?.status ?? ('active' as const) }, 'organisation.fund.save');
  const saving = useSaving();
  return (
    <Form right="organisation.fund.save" title={fund ? 'Edit the fund' : 'New fund'} saving={saving} fields={['name', 'external_id']} onCancel={cancel} onSave={async () => {
      const body = { ...f, version: fund?.version ?? 0 };
      if (await saving.save({ id, ...body }, (header) => core.PUT('/funds/{id}', { params: { path: { id }, header }, body }))) done();
    }}>
      <Fields>
        <TextField label="Fund name" required maxLength={80} value={f.name} onChange={(e) => set('name', e.target.value)} problem={saving.at('name')} />
        <TextField label="Code" maxLength={20} value={f.external_id} onChange={(e) => set('external_id', e.target.value)} problem={saving.at('external_id')} />
        <SelectField label="Status" value={f.status} onChange={(e) => set('status', e.target.value as 'active')} options={[{ value: 'active', name: 'Active' }, { value: 'inactive', name: 'Inactive' }]} />
      </Fields>
    </Form>
  );
}
