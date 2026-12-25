'use client';

import Link from 'next/link';
import { useSearchParams } from 'next/navigation';
import { useState } from 'react';
import { ButtonLink, Card, Fields, FindField, Note, PageHead, SelectField, TextField, type Choice } from '@binas/ui-web';
import { FilesField, type FileFacts } from '@binas/staff-web/clients/files';
import { clientsOf, findClients } from '@binas/staff-web/clients/find';
import { core } from '@binas/staff-web/core';
import { corrected } from '@binas/staff-web/correcting';
import { useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { newId } from '@binas/staff-web/new-id';
import { Form, Loaded } from '@binas/staff-web/parts';
import { home, payerChoices, type Payer } from './words';

const right = 'deaths.case.record';

/** The way from the page of a client. */
export const ToNewDeath = ({ id }: { id: string }) => (
  <Card title="The client died">
    <Note>Interest and penalties stop from the day of the death, and no money leaves the accounts any more. The next page asks for the paper about the death.</Note>
    <div className="row"><ButtonLink look="main" href={`${home}/new?client=${id}`}>Go on</ButtonLink></div>
  </Card>
);

export function NewDeath() {
  const asked = useSearchParams().get('client');
  const [client] = useState(() => (corrected(right)?.content.client_id as string | undefined) ?? asked);
  const first = useLoad<Choice[]>(`client ${client}`, async () => ({ data: client ? await clientsOf([client]) : [] }));
  return (
    <>
      <PageHead title="A client died" crumb={<><Link href={home}>Deaths</Link> / New</>} />
      <Loaded from={first}>{([of]) => <Write first={of} />}</Loaded>
    </>
  );
}

function Write({ first }: { first?: Choice }) {
  const [id] = useState(newId);
  const [client, setClient] = useState(first);
  const [files, setFiles] = useState<FileFacts[]>(() => corrected(right)?.files ?? []);
  const { f, set } = useForm({ died_on: '', told_by: '', family: '', relation: '', note: '', payer: 'insurer' as Payer | '' }, right);
  const saving = useSaving(right);
  return (
    <Form right={right} saving={saving} fields={['client_id', 'died_on', 'told_by', 'family', 'relation', 'note', 'files', 'payer']} onSave={async () => {
      if (!client) return saving.miss('client_id');
      if (!f.died_on) return saving.miss('died_on');
      if (!files.length) return saving.miss('files');
      const body = { client_id: client.id, died_on: f.died_on, told_by: f.told_by.trim(), family: f.family.trim(), relation: f.relation.trim() || undefined, note: f.note.trim() || undefined, files: files.map((x) => x.id), payer: f.payer || undefined };
      await saving.save({ id, ...body }, (header) => core.POST('/deaths/{id}/record', { params: { path: { id }, header }, body }));
    }}>
      <Note>When a second person agrees, interest and penalties stop from the day of the death. Savings pay nothing out until the family brings its paper, and money can still come in. The client gets no messages any more, so tell the family what comes next.</Note>
      <Fields>
        <FindField label="Client" required value={client} onChange={setClient} find={findClients('person')} problem={saving.at('client_id')} placeholder="Name, number or phone" />
        <TextField label="Died on" type="date" required value={f.died_on} onChange={(e) => set('died_on', e.target.value)} problem={saving.at('died_on')} />
        <FilesField label="Paper about the death" required value={files} onChange={setFiles} problem={saving.at('files') ?? saving.within('files')} />
        <TextField label="Who told us" required maxLength={120} value={f.told_by} onChange={(e) => set('told_by', e.target.value)} problem={saving.at('told_by')} />
        <TextField label="Who speaks for the family" required maxLength={120} value={f.family} onChange={(e) => set('family', e.target.value)} problem={saving.at('family')} hint="Name and phone number" />
        <TextField label="How this person is related" maxLength={60} value={f.relation} onChange={(e) => set('relation', e.target.value)} problem={saving.at('relation')} hint="For example wife, son or brother" />
        <SelectField label="Who pays the loans" value={f.payer} onChange={(e) => set('payer', e.target.value as typeof f.payer)} options={[...payerChoices, { value: '', name: 'Nobody knows yet' }]} problem={saving.at('payer')} hint="It can be another one for each loan later. Ask the insurer yourself: the system does not write to it" />
        <TextField label="Note" wide maxLength={300} value={f.note} onChange={(e) => set('note', e.target.value)} problem={saving.at('note')} />
      </Fields>
    </Form>
  );
}
