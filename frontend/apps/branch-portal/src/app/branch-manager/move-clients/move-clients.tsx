'use client';

import { useState } from 'react';
import { useSearchParams } from 'next/navigation';
import { Button, Fields, Note, PageHead, SelectField, Table, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { correctedHere } from '@binas/staff-web/correcting';
import { useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { Form, Loaded } from '@binas/staff-web/parts';
import { useOffice, useOfficers } from '../../../shared/cash/data';
import { OfficeTools } from '../../../shared/cash/lists';

type Officer = Schemas['Officer'];
type Line = { id: string; name: string; number: string; what: string };
const right = 'clients.officer.change';
const nobody = 'nobody';
/** So many clients go in one request at most. */
const most = 300;

/** Gives many clients of one member of staff to another one. */
export function MoveClients() {
  const { office, choose } = useOffice();
  const { makes } = useRights();
  const list = useOfficers(office?.id);
  return (
    <>
      <PageHead title="Move clients" crumb={office?.name} />
      <OfficeTools office={office} choose={choose} />
      {!makes(right) && <Note>A manager gives clients to another member of staff.</Note>}
      {office && makes(right) && <Loaded from={list}>{({ items }) => <Move key={office.id} office={office.id} officers={items} />}</Loaded>}
    </>
  );
}

function Move({ office, officers }: { office: string; officers: Officer[] }) {
  const asked = useSearchParams().get('from');
  const known = (id?: string | null) => officers.some((o) => (o.staff?.id ?? nobody) === id);
  const start = known(asked) ? asked! : officers.find((o) => o.staff && o.clients + o.groups > 0)?.staff?.id ?? nobody;
  const first = { from: correctedHere() ? nobody : start, to: '', clients: [] as string[], reason: '' };
  const { f, set, setForm } = useForm(first, right);
  const saving = useSaving(right);
  const from = f.from;
  const list = useLoad(`clients of ${from} in ${office}`, (signal) => clientsWith(from, office, signal));
  const all = list.data?.slice(0, most) ?? [];
  const name = (o: Officer) => o.staff?.name ?? 'Nobody';
  const count = (n: number) => (n === 1 ? '1 line' : `${n} lines`);
  return (
    <Form right={right} title="Who goes to whom" saving={saving} fields={['from', 'to', 'clients', 'reason']} wrong={f.clients.length === 0} onSave={async () => {
      if (!f.to) return saving.miss('to');
      const body = { from: from === nobody ? undefined : from, to: f.to, clients: f.clients, reason: f.reason.trim() };
      if (await saving.save(body, (header) => core.POST('/officers/clients', { params: { header }, body }))) { set('clients', []); list.again(); }
    }}>
      <Fields>
        <SelectField label="From" value={from} onChange={(e) => setForm({ ...f, from: e.target.value, clients: [] })} options={officers.map((o) => ({ value: o.staff?.id ?? nobody, name: name(o) }))} problem={saving.at('from')} />
        <SelectField label="To" required value={f.to} onChange={(e) => set('to', e.target.value)} options={[{ value: '', name: 'Choose' }, ...officers.flatMap((o) => (o.staff && o.staff.id !== from ? [{ value: o.staff.id, name: o.staff.name }] : []))]} problem={saving.at('to')} />
        <TextField label="Reason" required wide maxLength={300} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={saving.at('reason')} />
      </Fields>
      <Table label="Clients and groups" rows={list.data && all} rowKey={(c) => c.id} problem={list.problem?.text} empty="Nobody to move." columns={[
        { name: 'Client or group', cell: (c) => c.name },
        { name: 'Number', cell: (c) => <span className="num">{c.number}</span> },
        { name: 'What', cell: (c) => c.what },
        { name: 'Move', cell: (c) => <input type="checkbox" className="tick" aria-label={`Move ${c.name}`} checked={f.clients.includes(c.id)} onChange={(e) => set('clients', e.target.checked ? [...f.clients, c.id] : f.clients.filter((x) => x !== c.id))} /> },
      ]} />
      <div className="row">
        <Button disabled={!all.length} onClick={() => set('clients', f.clients.length === all.length ? [] : all.map((c) => c.id))}>{f.clients.length && f.clients.length === all.length ? 'Choose nobody' : 'Choose all'}</Button>
        <span className="soft">{count(f.clients.length)} chosen</span>
      </div>
      {saving.within('clients') && <Note tone="bad">{saving.within('clients')}</Note>}
      {(list.data?.length ?? 0) > most && <Note tone="wait">These are the first {most}. After this request you can choose the next ones.</Note>}
      <p className="soft">Members go along with their group. Accounts and open loan applications go along with their client. The history of a client keeps who looked after the client before.</p>
    </Form>
  );
}

/** Groups and centers first, then persons and companies, at most one more than fits into a request. */
async function clientsWith(staff: string, below: string, signal: AbortSignal): Promise<{ data?: Line[]; error?: unknown }> {
  const lines: Line[] = [];
  for (const kind of ['center', 'group'] as const) {
    const { data, error } = await core.GET('/groups', { params: { query: { kind, staff, below, limit: 100 } }, signal });
    if (!data) return { error };
    lines.push(...data.items.filter((g) => g.status === 'pending' || g.status === 'active').map((g) => ({ id: g.id, name: g.name, number: g.number, what: kind === 'group' ? 'Group, with its members' : 'Center, with its groups' })));
  }
  for (let cursor: string | undefined; lines.length <= most;) {
    const { data, error } = await core.GET('/clients', { params: { query: { staff, below, limit: 100, cursor } }, signal });
    if (!data) return { error };
    lines.push(...data.items.filter((c) => c.status === 'pending' || c.status === 'active').map((c) => ({ id: c.id, name: c.name, number: c.number, what: c.kind === 'company' ? 'Company' : 'Person' })));
    cursor = data.next;
    if (!cursor) break;
  }
  return { data: lines };
}
