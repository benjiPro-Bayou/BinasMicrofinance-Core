'use client';

import { useState, type ReactNode } from 'react';
import { Fields, FindField, Note, Pills, SelectField, TextArea, TextField, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import type { ClientForm } from '@binas/staff-web/clients/form';
import { statuses } from '@binas/staff-web/clients/words';
import { core } from '@binas/staff-web/core';
import { correctedHere } from '@binas/staff-web/correcting';
import { findOffices, findStaff, useForm, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { Form } from '@binas/staff-web/parts';

type To = Schemas['ClientStatusInput']['status'];
/** A client, a group or a center. */
export type Subject = { id: string; version: number; kind: Schemas['ClientKind']; status: Schemas['ClientStatus']; office: Schemas['Named']; staff?: Schemas['Named']; lists: ClientForm['lists'] };
/** With a last word, several actions share one right, such as closing and waking an account. */
export type Action = [right: string, name: string, content: ReactNode, what?: string];
type Props = { of: Subject; done: () => void };

const steps: Record<To, [name: string, list: string | undefined, note: string]> = {
  closed: ['Close', 'close_reason', 'All loans and accounts must be closed first. The record stays, and it can be opened again.'],
  rejected: ['Reject', 'reject_reason', 'The institution does not take this client.'],
  withdrawn: ['Withdraw', 'withdraw_reason', 'The client does not want to go on.'],
  active: ['Open again', undefined, 'Everything is checked again, also the watch lists.'],
};

export function useActions({ of, done }: Props, more: Action[] = []): Action[] {
  const { makes } = useRights();
  const { status } = of;
  const open = status === 'active' || status === 'pending';
  const to = (next: To): Action => ['clients.status.change', steps[next][0], <ChangeStatus key={next} of={of} to={next} done={done} />, next];
  const all: Action[] = [
    ...(open ? [
      ['clients.staff.assign', 'Who looks after', <Assign key="staff" of={of} done={done} />], ['clients.office.move', 'Move to another office', <Move key="office" of={of} done={done} />],
    ] as Action[] : []),
    ...more,
    ...(status === 'active' ? [to('closed')] : status === 'pending' ? [to('rejected'), to('withdrawn')] : status === 'merged' || status === 'deceased' ? [] : [to('active')]),
  ];
  return all.filter(([right]) => makes(right));
}

/** One form at a time. */
export function Actions({ items }: { items: Action[] }) {
  const [at, setAt] = useState(() => { const back = correctedHere(); return Math.max(0, items.findIndex(([right, , , to]) => right === back?.action && (!to || to === back.content.status || to === back.content.what))); });
  const now = items[at] ?? items[0];
  if (!now) return null;
  return (
    <>
      <Pills label="What to do" value={now[1]} onChange={(name) => setAt(items.findIndex((i) => i[1] === name))} options={items.map(([, name]) => ({ value: name, name }))} />
      <div className="stack" key={now[1]}>{now[2]}</div>
    </>
  );
}

function Assign({ of: { id, version, staff: now }, done }: Props) {
  const [staff, setStaff] = useState<Choice | undefined>(now);
  const saving = useSaving();
  return (
    <Form title="Who looks after" right="clients.staff.assign" saving={saving} fields={['staff_id']} onSave={async () => {
      const body = { version, staff_id: staff?.id };
      if (await saving.save({ id, what: 'staff', ...body }, (header) => core.POST('/clients/{id}/staff', { params: { path: { id }, header }, body }))) done();
    }}>
      <Fields><FindField label="Member of staff" value={staff} onChange={setStaff} find={findStaff} problem={saving.at('staff_id')} hint={`Now: ${now?.name ?? 'nobody'}. Empty for nobody`} /></Fields>
    </Form>
  );
}

function Move({ of: { id, version, office: now, kind }, done }: Props) {
  const right = 'clients.office.move';
  const { f, set } = useForm({ reason: '' }, right);
  const [office, setOffice] = useState<Choice>();
  const [staff, setStaff] = useState<Choice>();
  const saving = useSaving();
  return (
    <Form title="Move to another office" right={right} saving={saving} fields={['office_id', 'staff_id', 'reason']} onSave={async () => {
      const body = { version, office_id: office?.id ?? '', staff_id: staff?.id, reason: f.reason };
      if (await saving.save({ id, what: 'office', ...body }, (header) => core.POST('/clients/{id}/office', { params: { path: { id }, header }, body }))) done();
    }}>
      <Note>The manager of the new office agrees. {kind === 'group' ? 'All members move with the group.' : kind === 'center' ? 'All groups and their members move with the center.' : 'Loans, accounts and papers go along.'}</Note>
      <Fields>
        <FindField label="New office" required value={office} onChange={setOffice} find={findOffices} problem={saving.at('office_id')} hint={`Now: ${now.name}`} />
        <FindField label="Looked after by" value={staff} onChange={setStaff} find={findStaff} problem={saving.at('staff_id')} hint="Somebody of the new office" />
      </Fields>
      <TextArea label="Reason" required maxLength={200} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={saving.at('reason')} />
    </Form>
  );
}

function ChangeStatus({ of: { id, version, kind, lists, status }, to, done }: Props & { to: To }) {
  const right = 'clients.status.change';
  const { f, set } = useForm({ reason: '' }, right);
  const saving = useSaving();
  const [name, list, note] = steps[to];
  const reasons = list && lists[(kind === 'group' || kind === 'center') && to === 'closed' ? 'group_close_reason' : list];
  const field = { label: 'Reason', required: true, value: f.reason, problem: saving.at('reason') };
  return (
    <Form title={name} right={right} saving={saving} fields={['reason']} onSave={async () => {
      const body = { version, status: to, reason: f.reason };
      if (await saving.save({ id, what: 'status', ...body }, (header) => core.POST('/clients/{id}/status', { params: { path: { id }, header }, body }))) done();
    }}>
      <Note>Now: {statuses[status][0]}. {note}</Note>
      <Fields>{reasons
        ? <SelectField {...field} onChange={(e) => set('reason', e.target.value)} options={[{ value: '', name: 'Choose' }, ...reasons.map((value) => ({ value, name: value }))]} />
        : <TextField {...field} maxLength={200} onChange={(e) => set('reason', e.target.value)} />}</Fields>
    </Form>
  );
}
