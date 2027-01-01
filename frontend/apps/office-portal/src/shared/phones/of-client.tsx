'use client';

import Link from 'next/link';
import { Card, Chip, Details, Fields, Note, Table, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { Form, fullDay, fullTime, Loaded, SentForApproval } from '@binas/staff-web/parts';
import { ends, Number, PhoneState, placeOfPhone } from './words';

type Of = Schemas['ClientPhones'];
export const usePhones = (client: string) => useLoad(`phones of ${client}`, (signal) => core.GET('/clients/{id}/phones', { params: { path: { id: client } }, signal }));

/** The phones of one client, and how the client signs in. */
export function PhonesOfClient({ id }: { id: string }) {
  const phones = usePhones(id);
  const { makes } = useRights();
  return (
    <Loaded from={phones}>{(p) => (
      <>
        {p.waits && <Note tone="wait"><SentForApproval of={p.waits} /></Note>}
        {p.access ? <Access of={p.access} /> : <Note>This client does not use the client app. The client joins in the app itself, with an account number, the name and the phone number that are known here.</Note>}
        <PhoneTable of={p.items} />
        <Permissions id={id} />
        {p.access && !p.waits && makes(right) && <Reset id={id} done={phones.again} />}
      </>
    )}</Loaded>
  );
}

const Access = ({ of: a }: { of: NonNullable<Of['access']> }) => (
  <Card title="Sign in to the client app">
    <Details items={[
      ['Username', a.username], ['Since', fullTime(a.set_at)],
      ['PIN', a.pin_must_change ? <Chip tone="bad">Needs a new one</Chip> : a.pin_locked ? <Chip tone="wait">Locked for a while</Chip> : <Chip tone="good">In use</Chip>],
      ['Password', a.password_locked ? <Chip tone="wait">Locked for a while</Chip> : <Chip tone="good">In use</Chip>],
    ]} />
    <p className="soft">Nobody can see the PIN or the password. A client who forgot one of them makes a new one in the app, with the other one and a code.</p>
  </Card>
);

const uses: Record<Schemas['ClientPermissionWhat'], string> = { offers: 'Messages with offers', bureau: 'Questions to the credit bureau', partners: 'Data for partners and their offers' };
/** Only the client gives and takes these, in the app. */
function Permissions({ id }: { id: string }) {
  const list = useLoad(`permissions of ${id}`, (signal) => core.GET('/clients/{id}/permissions', { params: { path: { id } }, signal }));
  return (
    <Table label="What the client allows" rows={list.data?.items} rowKey={(p) => p.what} problem={list.problem?.text} empty="Nothing" columns={[
      { name: 'What the client allows', cell: (p) => uses[p.what] },
      { name: 'Answer', cell: (p) => <Chip tone={p.given ? 'good' : 'off'}>{p.given ? 'Yes' : 'No'}</Chip> },
      { name: 'Since', cell: (p) => (p.on_day ? fullDay(p.on_day) : 'Never asked') },
    ]} />
  );
}

export const PhoneTable = ({ of }: { of: Of['items'] }) => (
  <>
    <Table label="Phones" rows={of} rowKey={(r) => r.id} empty="No phone was registered yet." columns={[
      { name: 'Phone', cell: (r) => <Link href={placeOfPhone(r.id)}>{r.model}</Link> },
      { name: 'Number', cell: (r) => <Number last4={r.last4} /> },
      { name: 'From', cell: (r) => fullTime(r.active_at ?? r.started_at) },
      { name: 'Until', cell: (r) => (r.ended_at ? fullTime(r.ended_at) : '') },
      { name: 'Why it ended', cell: (r) => (r.reason ? ends[r.reason] : '') },
      { name: 'Status', cell: (r) => <PhoneState of={r} /> },
    ]} />
    <p className="soft">One phone is active at a time. An app that was installed again counts as a new phone.</p>
  </>
);

const right = 'devices.access.reset';
function Reset({ id, done }: { id: string; done: () => void }) {
  const { f, set } = useForm({ note: '' }, right);
  const saving = useSaving(right);
  return (
    <Form title="Take the access to the app away" right={right} saving={saving} fields={['note']} onSave={async () => {
      const body = { note: f.note.trim() };
      if (!body.note) return saving.miss('note');
      if (await saving.save({ id, ...body }, (header) => core.POST('/clients/{id}/app-access/reset', { params: { path: { id }, header }, body }))) done();
    }}>
      <Note tone="wait">For a client who lost the username, the password and the PIN. All phones are signed out, and the client joins again in the app with the ID. Money and accounts stay as they are.</Note>
      <Fields><TextField label="Why" wide required maxLength={300} value={f.note} onChange={(e) => set('note', e.target.value)} problem={saving.at('note')} /></Fields>
    </Form>
  );
}
