'use client';

import { useState } from 'react';
import { Button, CheckField, Chip, Fields, PageHead, SelectField, Table, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '../../../../core';
import { useForm, useLoad, useSaving } from '../../../../shared/data';
import { Form } from '../../../../shared/parts';
import { newId } from '../../../../shared/new-id';
import { Can } from '../../../../shared/me';

type PaymentType = Schemas['PaymentType'];

export function PaymentTypes() {
  const [edit, setEdit] = useState<PaymentType | 'new'>();
  const list = useLoad('payment types', (signal) => core.GET('/payment-types', { signal }));
  return (
    <>
      <PageHead title="Payment types" crumb="All organization"><Can make="organisation.payment_type.save"><Button look="main" onClick={() => setEdit('new')}>New payment type</Button></Can></PageHead>
      {edit && <Edit key={edit === 'new' ? 'new' : edit.id} type={edit === 'new' ? undefined : edit} last={list.data?.items.at(-1)?.position ?? 0} cancel={() => setEdit(undefined)} done={() => { setEdit(undefined); list.again(); }} />}
      <Table label="Payment types" rows={list.data?.items} rowKey={(p) => p.id} problem={list.problem?.text} columns={[
        { name: 'Type', cell: (p) => p.name },
        { name: 'Cash', cell: (p) => p.is_cash ? 'Yes' : 'No' },
        { name: 'Code', cell: (p) => p.code },
        { name: 'Position', right: true, cell: (p) => p.position },
        { name: 'Status', cell: (p) => p.status === 'active' ? <Chip tone="good">Active</Chip> : <Chip tone="off">Inactive</Chip> },
        { name: '', cell: (p) => <button type="button" className="text-button" aria-label={`Edit ${p.name}`} onClick={() => setEdit(p)}>Edit</button> },
      ]} />
    </>
  );
}

function Edit({ type: p, last, done, cancel }: { type?: PaymentType; last: number; done: () => void; cancel: () => void }) {
  const [id] = useState(() => p?.id ?? newId());
  const { f, set } = useForm({
    name: p?.name ?? '', code: p?.code ?? '', description: p?.description ?? '', is_cash: p?.is_cash ?? false, position: p?.position ?? last + 1, status: p?.status ?? ('active' as const),
  }, 'organisation.payment_type.save');
  const saving = useSaving();
  const { at } = saving;
  return (
    <Form right="organisation.payment_type.save" title={p ? 'Edit the payment type' : 'New payment type'} saving={saving} fields={['name', 'code', 'position']} onCancel={cancel} onSave={async () => {
      const body = { ...f, version: p?.version ?? 0 };
      if (await saving.save({ id, ...body }, (header) => core.PUT('/payment-types/{id}', { params: { path: { id }, header }, body }))) done();
    }}>
      <Fields>
        <TextField label="Name" required maxLength={60} value={f.name} onChange={(e) => set('name', e.target.value)} problem={at('name')} />
        <TextField label="Code" required maxLength={10} value={f.code} onChange={(e) => set('code', e.target.value.toUpperCase())} problem={at('code')} />
        <TextField label="Position" required inputMode="numeric" value={f.position || ''} onChange={(e) => set('position', Number(e.target.value.replace(/\D/g, '')))} problem={at('position')} />
        <TextField label="Description" maxLength={200} value={f.description} onChange={(e) => set('description', e.target.value)} />
        <SelectField label="Status" value={f.status} onChange={(e) => set('status', e.target.value as 'active')} options={[{ value: 'active', name: 'Active' }, { value: 'inactive', name: 'Inactive' }]} />
        <CheckField label="Is cash" checked={f.is_cash} onChange={(e) => set('is_cash', e.target.checked)} />
      </Fields>
    </Form>
  );
}
