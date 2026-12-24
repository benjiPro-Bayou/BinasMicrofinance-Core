'use client';

import { useState } from 'react';
import { Button, Fields, FindField, Note, SelectField, TextField, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '../../../../core';
import { doneNow, findOffices, useSaving } from '../../../../shared/data';
import { useRights } from '../../../../shared/me';
import { Form, Loaded } from '../../../../shared/parts';
import { reaches, useMatrix } from '../../../../shared/rights';
import { today } from '../user-form';

type UserFull = Schemas['UserFull'];
type Line = { role: string; office?: Choice; starts_on: string; ends_on: string };

/** The whole list of roles of a user, saved together. */
export function UserRoles({ user: u, system, done }: { user: Pick<UserFull, 'id' | 'version' | 'roles' | 'office'>; system?: boolean; done: (answer: Schemas['RightsSaved']) => void }) {
  const matrix = useMatrix();
  const { makes } = useRights();
  const may = makes('access.user.give_roles');
  const [lines, setLines] = useState<Line[]>(u.roles.map((r) => ({ role: r.role.id, office: r.office, starts_on: r.starts_on, ends_on: r.ends_on ?? '' })));
  const saving = useSaving();
  const set = (n: number, change: Partial<Line>) => setLines((now) => now.map((l, i) => i === n ? { ...l, ...change } : l));
  const fields = lines.flatMap((_, n) => ['role_id', 'office_id', 'starts_on', 'ends_on'].map((x) => `roles.${n}.${x}`));
  return (
    <Loaded from={matrix}>{(m) => (
      <Form right="access.user.give_roles" title="Roles" saving={saving} fields={fields} onSave={async () => {
        const body = { version: u.version, roles: lines.map((l) => ({ role_id: l.role, office_id: l.office?.id, starts_on: l.starts_on, ends_on: l.ends_on || undefined })) };
        let answer: Schemas['RightsSaved'] | undefined;
        const ok = await saving.save({ user: u.id, ...body }, async (header) => { const got = await core.PUT('/users/{id}/roles', { params: { path: { id: u.id }, header }, body }); answer = doneNow(got); return got; });
        if (ok && answer) done(answer);
      }}>
        {lines.length === 0 && <Note>{system ? 'This system has no role, so it can only see its own requests.' : 'This user has no role: they can sign in and see only the own account.'}</Note>}
        {lines.map((l, n) => {
          const role = m.roles.find((r) => r.id === l.role);
          return (
            <fieldset key={n} className="line">
              <legend>Role {n + 1}</legend>
              <Fields>
                <SelectField label="Role" required value={l.role} onChange={(e) => set(n, { role: e.target.value })} problem={saving.at(`roles.${n}.role_id`)} hint={role && reaches[role.offices]}
                  options={[{ value: '', name: 'Choose' }, ...m.roles.filter((r) => r.status === 'active' || r.id === l.role).map((r) => ({ value: r.id, name: r.name }))]} />
                <FindField label="Office" value={l.office} onChange={(office) => set(n, { office })} find={findOffices} placeholder={u.office.name} problem={saving.at(`roles.${n}.office_id`)} hint={`Empty means the office of the ${system ? 'system' : 'user'}`} />
                <TextField label="From" type="date" required value={l.starts_on} onChange={(e) => set(n, { starts_on: e.target.value })} problem={saving.at(`roles.${n}.starts_on`)} />
                <TextField label="Until" type="date" value={l.ends_on} onChange={(e) => set(n, { ends_on: e.target.value })} problem={saving.at(`roles.${n}.ends_on`)} hint="Empty means no end" />
              </Fields>
              {may && <div className="row"><Button aria-label={`Remove role ${n + 1}`} onClick={() => setLines((now) => now.filter((_, i) => i !== n))}>Remove</Button></div>}
            </fieldset>
          );
        })}
        {may && <div className="row"><Button onClick={() => setLines((now) => [...now, { role: '', starts_on: today(), ends_on: '' }])}>Add a role</Button></div>}
        <p className="soft">Nobody gives a right that they do not have. It counts from the next {system ? 'request of the system' : 'click of the user'}.</p>
      </Form>
    )}</Loaded>
  );
}
