'use client';

import { CheckField, Fields, FindField, SelectField, TextField, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { findOffices, useForm, useSaving } from '@binas/staff-web/data';
import { Form } from '@binas/staff-web/parts';

type Employee = Schemas['Employee'];

export function StaffForm({ id, employee: e, done }: { id: string; employee?: Employee; done: () => void }) {
  const { f, set } = useForm({
    first_name: e?.first_name ?? '', last_name: e?.last_name ?? '', loan_officer: e?.loan_officer ?? false, joined_on: e?.joined_on ?? '', external_id: e?.external_id ?? '',
    status: e?.status ?? ('active' as const), office: e?.office as Choice | undefined, mobile: undefined as string | undefined,
  }, 'organisation.employee.save');
  const saving = useSaving();
  const { at } = saving;
  return (
    <Form right="organisation.employee.save" title={e ? 'Edit the employee' : 'New employee'} saving={saving} fields={['first_name', 'last_name', 'office_id', 'mobile', 'joined_on', 'external_id']} onSave={async () => {
      const { office, ...rest } = f;
      const body = { ...rest, version: e?.version ?? 0, office_id: office?.id ?? '' };
      if (await saving.save({ id, ...body }, (header) => core.PUT('/employees/{id}', { params: { path: { id }, header }, body }))) done();
    }}>
      <Fields>
        <TextField label="First name" required maxLength={60} value={f.first_name} onChange={(x) => set('first_name', x.target.value)} problem={at('first_name')} />
        <TextField label="Last name" required maxLength={60} value={f.last_name} onChange={(x) => set('last_name', x.target.value)} problem={at('last_name')} />
        <FindField label="Office" required value={f.office} onChange={(c) => set('office', c)} find={findOffices} problem={at('office_id')} />
        <TextField label="Mobile number" type="tel" autoComplete="off" maxLength={30} value={f.mobile ?? ''} onChange={(x) => set('mobile', x.target.value || undefined)} problem={at('mobile')}
          hint={e?.mobile ? `Saved: ${e.mobile}. Leave it empty to keep it.` : 'For the code at sign in'} />
        <TextField label="Joined on" type="date" required value={f.joined_on} onChange={(x) => set('joined_on', x.target.value)} problem={at('joined_on')} />
        <TextField label="Staff code" maxLength={30} value={f.external_id} onChange={(x) => set('external_id', x.target.value)} problem={at('external_id')} />
        {e && <SelectField label="Status" value={f.status} onChange={(x) => set('status', x.target.value as 'active')} options={[{ value: 'active', name: 'Active' }, { value: 'inactive', name: 'Inactive' }]} />}
        <CheckField label="Is a loan officer" checked={f.loan_officer} onChange={(x) => set('loan_officer', x.target.checked)} />
      </Fields>
    </Form>
  );
}
