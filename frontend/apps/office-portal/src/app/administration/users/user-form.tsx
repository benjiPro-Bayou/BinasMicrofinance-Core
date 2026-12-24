'use client';

import { CheckField, Fields, FindField, Note, SelectField, TextField, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '../../../core';
import { findOffices, findStaff, useForm, useSaving } from '../../../shared/data';
import { Form } from '../../../shared/parts';

type User = Schemas['UserFull'];

function today() {
  const at = new Date();
  return [at.getFullYear(), at.getMonth() + 1, at.getDate()].map((n) => String(n).padStart(2, '0')).join('-');
}

export function UserForm({ id, user: u, done }: { id: string; user?: User; done: (answer: Schemas['CodeSent']) => void }) {
  const { f, set } = useForm({
    username: u?.username ?? '', first_name: u?.first_name ?? '', last_name: u?.last_name ?? '', email: u?.email ?? '', phone: '',
    administrator: u?.administrator ?? false, needs_app: u?.needs_app ?? false, starts_on: u?.starts_on ?? today(), ends_on: u?.ends_on ?? '', status: u?.status ?? ('active' as const),
    office: u?.office as Choice | undefined, employee: u?.employee as Choice | undefined,
  });
  const saving = useSaving();
  const { at } = saving;
  return (
    <Form title={u ? 'Edit the user' : 'New user'} saving={saving} fields={['username', 'first_name', 'last_name', 'email', 'phone', 'office_id', 'employee_id', 'starts_on', 'ends_on']} onSave={async () => {
      const { office, employee, phone, ends_on, ...rest } = f;
      const body = { ...rest, version: u?.version ?? 0, language: u?.language, phone: u ? undefined : phone, ends_on: ends_on || undefined, office_id: office?.id ?? '', employee_id: employee?.id };
      let answer: Schemas['CodeSent'] | undefined;
      const ok = await saving.save({ id, ...body }, async (header) => {
        const got = await core.PUT('/users/{id}', { params: { path: { id }, header }, body });
        answer = got.data;
        return got;
      });
      if (ok && answer) done(answer);
    }}>
      <Fields>
        <TextField label="Username" required readOnly={!!u} autoCapitalize="none" autoComplete="off" spellCheck={false} maxLength={40} value={f.username} onChange={(e) => set('username', e.target.value)}
          problem={at('username')} hint={u ? 'It stays as it is' : 'For example selam.bekele. It cannot be changed later.'} />
        {!u && <TextField label="Phone number for codes" type="tel" required autoComplete="off" maxLength={30} value={f.phone} onChange={(e) => set('phone', e.target.value)} problem={at('phone')} />}
        <TextField label="Email" type="email" autoComplete="off" maxLength={120} value={f.email} onChange={(e) => set('email', e.target.value)} problem={at('email')} />
        <TextField label="First name" required autoComplete="off" maxLength={60} value={f.first_name} onChange={(e) => set('first_name', e.target.value)} problem={at('first_name')} />
        <TextField label="Last name" required autoComplete="off" maxLength={60} value={f.last_name} onChange={(e) => set('last_name', e.target.value)} problem={at('last_name')} />
        <FindField label="Office" required value={f.office} onChange={(c) => set('office', c)} find={findOffices} problem={at('office_id')} hint="A user of a district sees every branch in it" />
        <FindField label="Employee" value={f.employee} onChange={(c) => set('employee', c)} find={findStaff} problem={at('employee_id')} />
        <TextField label="Access starts on" type="date" required value={f.starts_on} onChange={(e) => set('starts_on', e.target.value)} problem={at('starts_on')} />
        <TextField label="Access ends on" type="date" value={f.ends_on} onChange={(e) => set('ends_on', e.target.value)} problem={at('ends_on')} hint="Empty means no end" />
        {u && <SelectField label="Status" value={f.status} onChange={(e) => set('status', e.target.value as User['status'])} options={[{ value: 'active', name: 'Active' }, { value: 'disabled', name: 'Disabled' }]} />}
        <CheckField label="Administrator" checked={f.administrator} onChange={(e) => set('administrator', e.target.checked)} />
        <CheckField label="Needs an authenticator app" checked={f.needs_app} onChange={(e) => set('needs_app', e.target.checked)} />
      </Fields>
      <Note>{u ? 'A change of the rights or a disabled user ends all sessions of this user.' : 'The user gets a code by SMS and chooses the password. Nobody else ever sees it.'} Roles come with piece 1G. Until then a user who is not an administrator can sign in, but not open the administration.</Note>
    </Form>
  );
}
