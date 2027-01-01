'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, Chip, Note, Pills, SelectField, Table, Tabs } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { Went } from '@binas/staff-web/parts';
import { doneNow, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { LevelField, LevelKey, Warnings, type Level, type Matrix, type Role } from '../../../shared/rights';

type Cells = Record<string, Level | 'none'>;
const key = (role: string, action: string) => `${role} ${action}`;
const atOnce = 5;

/** The rights of some roles, group by group. Changes of all groups are saved together. */
export function MatrixTable({ matrix, roles, again }: { matrix: Matrix; roles: Role[]; again: () => void }) {
  const [changes, setChanges] = useState<Cells>({});
  const [from, setFrom] = useState(0);
  const [warnings, setWarnings] = useState<Schemas['Together'][]>();
  const saving = useSaving('access.matrix.save');
  const may = useRights().makes('access.matrix.save');
  const saved: Cells = Object.fromEntries(roles.flatMap((r) => r.rights.map((x) => [key(r.id, x.action), x.level])));
  const largest = new Map(roles.flatMap((r) => r.rights.map((x) => [key(r.id, x.action), x.largest])));
  const set = (cell: string, level: Level | 'none') => setChanges((now) => {
    const next = { ...now, [cell]: level };
    if (level === (saved[cell] ?? 'none')) delete next[cell];
    return next;
  });
  const save = async () => {
    const body = { version: matrix.version, cells: Object.entries(changes).map(([cell, level]) => {
      const [role_id = '', action = ''] = cell.split(' ');
      return { role_id, action, level: level === 'none' ? undefined : level, largest: level === 'none' || level === 'see' ? undefined : largest.get(cell) };
    }) };
    let answer: Schemas['RightsSaved'] | undefined;
    if (await saving.save(body, async (header) => { const got = await core.PUT('/role-matrix', { params: { header }, body }); answer = doneNow(got); if (got.response.status === 202) setChanges({}); return got; })) {
      setWarnings(answer?.warnings);
      setChanges({});
      again();
    }
  };
  const count = Object.keys(changes).length;
  const shown = roles.slice(from, from + atOnce);
  const groups = [...new Set(matrix.actions.map((a) => a.group))];
  return (
    <>
      <LevelKey />
      {roles.length > atOnce && <Pills label="Roles" value={String(from)} onChange={(v) => setFrom(Number(v))}
        options={Array.from({ length: Math.ceil(roles.length / atOnce) }, (_, n) => ({ value: String(n * atOnce), name: [roles[n * atOnce], roles.slice(n * atOnce, n * atOnce + atOnce).at(-1)].map((r) => r?.name).filter((x, i, all) => all.indexOf(x) === i).join(' to ') }))} />}
      <Tabs label="Kinds of actions" items={groups.map((group) => ({ name: group, content: (
        <Table label={`Rights: ${group}`} rows={matrix.actions.filter((a) => a.group === group)} rowKey={(a) => a.action} columns={[
          { name: 'Action', cell: (a) => <>{a.text} {!a.given && <Chip tone="wait">Nobody has it yet</Chip>}</> },
          ...shown.map((r) => ({ name: r.name, cell: (a: Schemas['MatrixAction']) => {
            const cell = key(r.id, a.action);
            return <LevelField label={`${r.name}: ${a.text}`} action={a} value={changes[cell] ?? saved[cell] ?? 'none'} changed={cell in changes} disabled={!may} onChange={(l) => set(cell, l)} />;
          } })),
        ]} />
      ) }))} />
      <Went saving={saving} />
      <Warnings of={warnings} />
      {saving.saved && !count && !warnings?.length && <Note tone="good">Saved. It counts from the next click of every user.</Note>}
      {may ? (
        <div className="row">
          <Button look="main" disabled={!count || saving.busy} onClick={() => void save()}>{saving.busy ? 'Sending' : 'Send for approval'}</Button>
          {count > 0 && <Button onClick={() => setChanges({})}>Take back</Button>}
          <strong aria-live="polite">{count === 0 ? 'No changes yet' : count === 1 ? '1 change' : `${count} changes`}</strong>
        </div>
      ) : <Note>You can look at the rights, but not change them.</Note>}
    </>
  );
}

export function MatrixTab({ matrix, again }: { matrix: Matrix; again: () => void }) {
  return (
    <>
      <p className="soft">Who can do what, for all roles at once. Nothing is fixed in the program. An action that a new release brings starts with nobody.</p>
      <MatrixTable key={matrix.version} matrix={matrix} roles={matrix.roles.filter((r) => r.status === 'active')} again={again} />
    </>
  );
}

const conflictLevels = [{ value: 'see', name: 'See' }, { value: 'make', name: 'Make' }, { value: 'check', name: 'Check' }];

/** Chooses an action and a level of it. */
export function RightField({ label, matrix, action, level, problem, onChange }: {
  label: string; matrix: Matrix; action: string; level: string; problem?: string; onChange: (action: string, level: string) => void;
}) {
  const known = matrix.actions.find((a) => a.action === action);
  return (
    <>
      <SelectField label={label} required value={action} problem={problem} onChange={(e) => onChange(e.target.value, matrix.actions.find((a) => a.action === e.target.value)?.levels.includes('make') ? level : 'see')}
        options={[{ value: '', name: 'Choose' }, ...matrix.actions.map((a) => ({ value: a.action, name: `${a.group}: ${a.text}` }))]} />
      <SelectField label={`${label}, level`} value={level} onChange={(e) => onChange(action, e.target.value)} options={known && !known.levels.includes('make') ? conflictLevels.slice(0, 1) : conflictLevels} />
    </>
  );
}

export const RoleLink = ({ role }: { role: Role }) => <Link href={`/administration/roles/${role.id}`}>{role.name}</Link>;
