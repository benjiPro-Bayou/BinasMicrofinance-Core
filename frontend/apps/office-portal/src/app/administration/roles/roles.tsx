'use client';

import { useRouter } from 'next/navigation';
import { useState } from 'react';
import { Button, Card, CheckField, Chip, Confirm, Fields, Note, PageHead, Pager, SelectField, Table, Tabs, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { doneNow, useForm, useLoad, usePages, useSaving } from '@binas/staff-web/data';
import { Can } from '@binas/staff-web/me';
import { newId } from '@binas/staff-web/new-id';
import { Went, Form, fullTime, Loaded } from '@binas/staff-web/parts';
import { levels, reaches, useMatrix, Warnings, type Matrix } from '../../../shared/rights';
import { MatrixTab, RightField, RoleLink } from './matrix';
import { RoleForm } from './role-form';

export function Roles() {
  const matrix = useMatrix();
  const [open, setOpen] = useState(0);
  const [id] = useState(newId);
  const router = useRouter();
  return (
    <>
      <PageHead title="Roles and role matrix" crumb="Users"><Can make="access.role.save"><Button look="main" onClick={() => setOpen(4)}>New role</Button></Can></PageHead>
      <Loaded from={matrix}>{(m) => (
        <Tabs label="Roles" open={open} onOpen={setOpen} items={[
          { name: 'Role matrix', content: <MatrixTab matrix={m} again={matrix.again} /> },
          { name: 'Roles', content: <List matrix={m} /> },
          { name: 'Do not fit together', content: <Conflicts matrix={m} /> },
          { name: 'Versions', content: <Versions matrix={m} again={matrix.again} /> },
          { name: 'New role', content: <RoleForm id={id} roles={m.roles} done={() => router.push(`/administration/roles/${id}`)} /> },
        ]} />
      )}</Loaded>
    </>
  );
}

function List({ matrix }: { matrix: Matrix }) {
  return (
    <Table label="Roles" rows={matrix.roles} rowKey={(r) => r.id} columns={[
      { name: 'Role', cell: (r) => <><RoleLink role={r} /> {r.own && <Chip>You have it</Chip>}</> },
      { name: 'What it is for', cell: (r) => r.description || 'Not described' },
      { name: 'Offices', cell: (r) => reaches[r.offices] },
      { name: 'Rights', right: true, cell: (r) => r.rights.length },
      { name: 'Users', right: true, cell: (r) => r.users },
      { name: 'Status', cell: (r) => <Chip tone={r.status === 'active' ? 'good' : 'off'}>{r.status === 'active' ? 'Active' : 'Disabled'}</Chip> },
    ]} />
  );
}

type Conflict = Schemas['Conflict'];

function Conflicts({ matrix }: { matrix: Matrix }) {
  const list = useLoad('conflicts', (signal) => core.GET('/conflicts', { signal }));
  const [edit, setEdit] = useState<Conflict | 'new'>();
  const text = (action: string) => matrix.actions.find((a) => a.action === action)?.text ?? action;
  return (
    <>
      <p className="soft">Two rights that one person should not have together. The system warns, or it refuses to give the second one.</p>
      <Can make="access.conflict.save"><div className="row"><Button onClick={() => setEdit('new')}>Add two rights</Button></div></Can>
      {edit && <ConflictForm key={edit === 'new' ? 'new' : edit.id} matrix={matrix} conflict={edit === 'new' ? undefined : edit} cancel={() => setEdit(undefined)} done={() => { setEdit(undefined); list.again(); }} />}
      <Table label="Do not fit together" rows={list.data?.items} rowKey={(c) => c.id} problem={list.problem?.text} empty="No pair yet." columns={[
        { name: 'First right', cell: (c) => `${text(c.first_action)}: ${levels[c.first_level]}` },
        { name: 'Second right', cell: (c) => `${text(c.second_action)}: ${levels[c.second_level]}` },
        { name: 'Why', cell: (c) => c.why },
        { name: 'Then', cell: (c) => c.status === 'disabled' ? <Chip tone="off">Off</Chip> : c.refuse ? <Chip tone="bad">Refuse</Chip> : <Chip tone="wait">Warn</Chip> },
        { name: 'Who has both', cell: (c) => c.who.length ? c.who.map((w) => w.name).join(', ') : 'Nobody' },
        { name: '', cell: (c) => <Can make="access.conflict.save"><Button aria-label={`Edit ${text(c.first_action)} and ${text(c.second_action)}`} onClick={() => setEdit(c)}>Edit</Button></Can> },
      ]} />
    </>
  );
}

function ConflictForm({ matrix, conflict: c, cancel, done }: { matrix: Matrix; conflict?: Conflict; cancel: () => void; done: () => void }) {
  const [id] = useState(() => c?.id ?? newId());
  const { f, set, setForm } = useForm({
    first_action: c?.first_action ?? '', first_level: c?.first_level ?? ('make' as const), second_action: c?.second_action ?? '', second_level: c?.second_level ?? ('make' as const),
    refuse: c?.refuse ?? false, why: c?.why ?? '', status: c?.status ?? ('active' as const),
  }, 'access.conflict.save');
  const saving = useSaving();
  type L = Conflict['first_level'];
  return (
    <Form right="access.conflict.save" title={c ? 'Edit' : 'Two rights that do not fit together'} saving={saving} fields={['first_action', 'second_action', 'why']} onCancel={cancel} onSave={async () => {
      const body = { ...f, version: c?.version ?? 0 };
      if (await saving.save({ id, ...body }, (header) => core.PUT('/conflicts/{id}', { params: { path: { id }, header }, body }))) done();
    }}>
      <Fields>
        <RightField label="First right" matrix={matrix} action={f.first_action} level={f.first_level} problem={saving.at('first_action')} onChange={(a, l) => setForm({ ...f, first_action: a, first_level: l as L })} />
        <RightField label="Second right" matrix={matrix} action={f.second_action} level={f.second_level} problem={saving.at('second_action')} onChange={(a, l) => setForm({ ...f, second_action: a, second_level: l as L })} />
        <TextField label="Why" required maxLength={200} value={f.why} onChange={(e) => set('why', e.target.value)} problem={saving.at('why')} />
        <SelectField label="When somebody gets both" value={f.refuse ? 'refuse' : 'warn'} onChange={(e) => set('refuse', e.target.value === 'refuse')} options={[{ value: 'warn', name: 'Warn' }, { value: 'refuse', name: 'Refuse' }]} />
        <CheckField label="In use" checked={f.status === 'active'} onChange={(e) => set('status', e.target.checked ? 'active' : 'disabled')} />
      </Fields>
    </Form>
  );
}

function Versions({ matrix, again }: { matrix: Matrix; again: () => void }) {
  const pages = usePages('versions');
  const list = useLoad(`${matrix.version}${pages.cursor}`, (signal) => core.GET('/role-matrix/versions', { params: { query: { cursor: pages.cursor } }, signal }));
  const [ask, setAsk] = useState<number>();
  const [warnings, setWarnings] = useState<Schemas['Together'][]>();
  const saving = useSaving('access.matrix.save');
  const use = async () => {
    if (ask === undefined) return;
    const body = { version: matrix.version };
    let answer: Schemas['RightsSaved'] | undefined;
    const ok = await saving.save({ use: ask, ...body }, async (header) => { const got = await core.POST('/role-matrix/versions/{number}/use', { params: { path: { number: ask }, header }, body }); answer = doneNow(got); return got; });
    setAsk(undefined);
    if (ok) { setWarnings(answer?.warnings); again(); }
  };
  return (
    <>
      <Went saving={saving} />
      <Warnings of={warnings} />
      <Loaded from={list}>{({ items, next }) => (
        <>
          {items.map((v) => (
            <Card key={v.number} title={`Version ${v.number}`} right={v.number === matrix.version ? <Chip tone="good">In use</Chip>
              : <Can make="access.matrix.save"><Button aria-label={`Use version ${v.number} again`} onClick={() => setAsk(v.number)}>Use again</Button></Can>}>
              <p className="soft">{fullTime(v.made_at)}, {v.made_by}</p>
              {v.changes.length > 6 ? <details><summary>{v.changes.length} changes</summary><Changes of={v.changes} /></details> : <Changes of={v.changes} />}
            </Card>
          ))}
          {(pages.previous || next) && <Pager from={pages.page * 20 + 1} shown={items.length} count={matrix.version} thing="versions" onPrevious={pages.previous} onNext={pages.next(next)} />}
        </>
      )}</Loaded>
      <Confirm open={ask !== undefined} title={`Use version ${ask} again?`} action="Send for approval" busy={saving.busy} onClose={() => setAsk(undefined)} onConfirm={() => void use()}>
        <p>Every role gets the rights that it had in that version. Roles that are newer stay as they are. It counts from the next click of every user.</p>
      </Confirm>
    </>
  );
}

const Changes = ({ of }: { of: Schemas['MatrixDifference'][] }) => (
  <ul className="changes">{of.map((d) => <li key={d.role + d.what}><strong>{d.role}</strong>, {d.what}: {d.old} to {d.new}</li>)}</ul>
);
