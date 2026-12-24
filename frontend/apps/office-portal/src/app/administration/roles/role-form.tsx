'use client';

import { CheckField, Fields, SelectField, TextArea, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '../../../core';
import { useForm, useSaving } from '../../../shared/data';
import { Form } from '../../../shared/parts';
import { reaches, type Role } from '../../../shared/rights';

/** The name of a role, where it applies, and when. Its rights are in the matrix. */
export function RoleForm({ id, role, roles, done }: { id: string; role?: Role; roles: Role[]; done: (answer: Schemas['RightsSaved']) => void }) {
  const { f, set } = useForm({
    name: role?.name ?? '', description: role?.description ?? '', offices: role?.offices ?? ('own' as const), working_hours: role?.working_hours ?? false,
    known_network: role?.known_network ?? false, needs_app: role?.needs_app ?? false, exports: role?.exports ?? false, status: role?.status ?? ('active' as const), copy_of: '',
  });
  const saving = useSaving();
  return (
    <Form right="access.role.save" title={role ? 'Edit the role' : 'New role'} action={role ? 'Save' : 'Create the role'} saving={saving} fields={['name', 'copy_of', 'known_network', 'exports']} onSave={async () => {
      const { copy_of, ...rest } = f;
      const body = { ...rest, version: role?.version ?? 0, copy_of: copy_of || undefined };
      let answer: Schemas['RightsSaved'] | undefined;
      const ok = await saving.save({ id, ...body }, async (header) => { const got = await core.PUT('/roles/{id}', { params: { path: { id }, header }, body }); answer = got.data; return got; });
      if (ok && answer) done(answer);
    }}>
      <Fields>
        <TextField label="Role name" required maxLength={40} value={f.name} onChange={(e) => set('name', e.target.value)} problem={saving.at('name')} />
        {!role && <SelectField label="Start from" value={f.copy_of} onChange={(e) => set('copy_of', e.target.value)} problem={saving.at('copy_of')} hint="A copy has the same rights to start with"
          options={[{ value: '', name: 'An empty role' }, ...roles.map((r) => ({ value: r.id, name: r.name }))]} />}
        {role && <SelectField label="Status" value={f.status} onChange={(e) => set('status', e.target.value as Role['status'])} options={[{ value: 'active', name: 'Active' }, { value: 'disabled', name: 'Disabled, its rights do not count' }]} />}
        <SelectField label="Offices" value={f.offices} onChange={(e) => set('offices', e.target.value as Role['offices'])} hint="Counted from the office of the user" options={Object.entries(reaches).map(([value, name]) => ({ value, name }))} />
        <TextArea label="Description" maxLength={300} rows={2} value={f.description} onChange={(e) => set('description', e.target.value)} />
      </Fields>
      <h3>When and how</h3>
      <Fields>
        <CheckField label="Working hours only" checked={f.working_hours} onChange={(e) => set('working_hours', e.target.checked)} />
        <CheckField label="Only from a network of the institution" checked={f.known_network} onChange={(e) => set('known_network', e.target.checked)} />
        <CheckField label="Needs an authenticator app" checked={f.needs_app} onChange={(e) => set('needs_app', e.target.checked)} />
        <CheckField label="Can take data out as a file" checked={f.exports} onChange={(e) => set('exports', e.target.checked)} />
      </Fields>
      {(saving.at('known_network') ?? saving.at('exports')) && <p className="field-problem" role="alert">{saving.at('known_network') ?? saving.at('exports')}</p>}
      <p className="soft">The working hours and the networks are in the security settings. Days off come from the calendar of the office.</p>
    </Form>
  );
}
