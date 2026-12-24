'use client';

import { Fields, FindField, Note, SelectField, TextArea, TextField, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { findOffices, findUsers, useForm, useSaving } from '@binas/staff-web/data';
import { Form } from '@binas/staff-web/parts';
import { today } from '../../users/user-form';

type System = Schemas['OtherSystemFull'];

export function SystemForm({ id, system: s, done, cancel }: { id: string; system?: System; done: () => void; cancel?: () => void }) {
  const { f, set } = useForm({
    username: s?.username ?? '', name: s?.name ?? '', purpose: s?.purpose ?? '', networks: s?.networks ?? [], requests_a_minute: String(s?.requests_a_minute ?? 120),
    starts_on: s?.starts_on ?? today(), ends_on: s?.ends_on ?? '', status: s?.status ?? ('active' as const), office: s?.office as Choice | undefined, responsible: s?.responsible as Choice | undefined,
  }, 'access.system.save');
  const saving = useSaving();
  const { at } = saving;
  const network = saving.problem?.field?.startsWith('networks') ? saving.problem.text : undefined;
  return (
    <Form right="access.system.save" title={s ? 'Edit the system' : 'New system'} saving={saving} onCancel={cancel}
      fields={['username', 'name', 'purpose', 'office_id', 'responsible_id', 'requests_a_minute', 'starts_on', 'ends_on', ...(network ? [saving.problem?.field ?? ''] : [])]} onSave={async () => {
        const { office, responsible, ends_on, requests_a_minute, networks, ...rest } = f;
        const body = {
          ...rest, version: s?.version ?? 0, ends_on: ends_on || undefined, office_id: office?.id ?? '', responsible_id: responsible?.id ?? '',
          networks: networks.map((n) => n.trim()).filter(Boolean), requests_a_minute: Number(requests_a_minute) || 0,
        };
        if (await saving.save({ id, ...body }, (header) => core.PUT('/systems/{id}', { params: { path: { id }, header }, body }))) done();
      }}>
      <Fields>
        <TextField label="Name" required maxLength={60} value={f.name} onChange={(e) => set('name', e.target.value)} problem={at('name')} hint="For example Payroll" />
        <TextField label="Short name" required readOnly={!!s} autoCapitalize="none" autoComplete="off" spellCheck={false} maxLength={40} value={f.username} onChange={(e) => set('username', e.target.value)}
          problem={at('username')} hint={s ? 'It stays as it is' : 'For example payroll. It cannot be changed later.'} />
        <TextField label="Purpose" required maxLength={300} value={f.purpose} onChange={(e) => set('purpose', e.target.value)} problem={at('purpose')} hint="What it does here" />
        <FindField label="Office" required value={f.office} onChange={(c) => set('office', c)} find={findOffices} problem={at('office_id')} hint="Its roles count for this office, or for those below it" />
        <FindField label="Who answers for it" required value={f.responsible} onChange={(c) => set('responsible', c)} find={findUsers} problem={at('responsible_id')} hint="This person never checks what the system asks" />
        <TextField label="Requests in one minute" required inputMode="numeric" maxLength={4} value={f.requests_a_minute} onChange={(e) => set('requests_a_minute', e.target.value)} problem={at('requests_a_minute')} hint="At most 6000" />
        <TextField label="Starts on" type="date" required value={f.starts_on} onChange={(e) => set('starts_on', e.target.value)} problem={at('starts_on')} />
        <TextField label="Ends on" type="date" value={f.ends_on} onChange={(e) => set('ends_on', e.target.value)} problem={at('ends_on')} hint="Empty means no end" />
        {s && <SelectField label="Status" value={f.status} onChange={(e) => set('status', e.target.value as System['status'])} options={[{ value: 'active', name: 'Active' }, { value: 'disabled', name: 'Disabled' }]} />}
        <TextArea label="Network addresses it comes from" rows={3} value={f.networks.join('\n')} onChange={(e) => set('networks', e.target.value.split('\n'))} problem={network} hint="One on each line, for example 10.1.0.0/16" />
      </Fields>
      {f.networks.every((n) => !n.trim()) && <Note tone="wait">Without an address the key works from everywhere. Write one if you know it, so that a stolen key is useless elsewhere.</Note>}
      {!s && <Note>After the second person approved, open the system and give it a role and a key.</Note>}
    </Form>
  );
}
