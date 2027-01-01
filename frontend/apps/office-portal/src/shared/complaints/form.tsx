'use client';

import Link from 'next/link';
import { useSearchParams } from 'next/navigation';
import { useState } from 'react';
import { ButtonLink, Card, Fields, FindField, Note, PageHead, SelectField, TextArea, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { FilesField, type FileFacts } from '@binas/staff-web/clients/files';
import { clientsOf, findClients } from '@binas/staff-web/clients/find';
import { core } from '@binas/staff-web/core';
import { findStaff, useLoad, useSaving } from '@binas/staff-web/data';
import { useMe } from '@binas/staff-web/me';
import { newId } from '@binas/staff-web/new-id';
import { Form, fullDay, Loaded } from '@binas/staff-web/parts';
import { about, came, home, options, ways } from './words';

const right = 'complaints.complaint.take';

export function NewComplaint() {
  const asked = useSearchParams().get('client');
  const first = useLoad<Choice[]>(`client ${asked}`, async () => ({ data: asked ? await clientsOf([asked]) : [] }));
  const [last, setLast] = useState<string>();
  const [round, setRound] = useState(0);
  return (
    <>
      <PageHead title="New complaint" crumb={<><Link href={home}>Complaints</Link> / New</>} />
      {last ? <Written id={last} again={() => { setLast(undefined); setRound(round + 1); }} /> : <Loaded from={first}>{([client]) => <Take key={round} first={round ? undefined : client} done={setLast} />}</Loaded>}
    </>
  );
}

/** The number, to say to the client. */
function Written({ id, again }: { id: string; again: () => void }) {
  const one = useLoad(id, (signal) => core.GET('/complaints/{id}', { params: { path: { id } }, signal }));
  return (
    <Loaded from={one}>{({ complaint: c }) => (
      <Card title={`Complaint ${c.number}`}>
        <Note tone="good">Written down. Tell {c.client.name} the number {c.number}. The answer comes until {fullDay(c.due_on)}, from {c.owner.name}.</Note>
        <p className="soft">A client with a phone gets the number by SMS too. A second person looks at it afterwards.</p>
        <div className="row"><ButtonLink look="main" href={`${home}/${id}`}>Open it</ButtonLink><button type="button" className="text-button" onClick={again}>Write down another one</button></div>
      </Card>
    )}</Loaded>
  );
}

function Take({ first, done }: { first?: Choice; done: (id: string) => void }) {
  const { me } = useMe();
  const [id] = useState(newId);
  const [client, setClient] = useState(first);
  const [person, setPerson] = useState<Choice>();
  const [files, setFiles] = useState<FileFacts[]>([]);
  const [f, setForm] = useState({ came: 'branch' as Schemas['ComplaintCame'], about: '' as Schemas['ComplaintAbout'] | '', way: 'sms' as Schemas['ComplaintWay'], said: '', owner: '' });
  const set = <K extends keyof typeof f>(key: K, value: (typeof f)[K]) => setForm((now) => ({ ...now, [key]: value }));
  const saving = useSaving(right);
  const of = f.about === 'person' ? person?.id : undefined;
  const people = useLoad<Schemas['NamedList']>(`people ${client?.id} ${of}`, async (signal) => {
    if (!client) return {};
    const { data, error } = await core.GET('/clients/{id}', { params: { path: { id: client.id } }, signal });
    return data ? core.GET('/complaints/people', { params: { query: { office: data.client.office.id, about: of } }, signal }) : { error };
  });
  const owners = people.data?.items ?? [];
  const owner = owners.find((o) => o.id === f.owner)?.id ?? owners.find((o) => o.id === me?.id)?.id ?? owners[0]?.id ?? '';
  return (
    <Form right={right} atOnce action="Write it down" saving={saving} fields={['client_id', 'came', 'about', 'person_id', 'way', 'said', 'files', 'owner_id']} onSave={async () => {
      if (!client) return saving.miss('client_id');
      if (!f.about) return saving.miss('about');
      const body = { client_id: client.id, came: f.came, about: f.about, person_id: of, way: f.way, said: f.said.trim(), owner_id: owner, files: files.map((x) => x.id) };
      if (await saving.save({ id, ...body }, (header) => core.PUT('/complaints/{id}', { params: { path: { id }, header }, body }))) done(id);
    }}>
      <Fields>
        <FindField label="Client" required value={client} onChange={setClient} find={findClients()} problem={saving.at('client_id')} />
        <SelectField label="Came by" required value={f.came} onChange={(e) => set('came', e.target.value as typeof f.came)} options={options(came).filter((o) => o.value !== 'app')} />
        <SelectField label="About" required value={f.about} onChange={(e) => set('about', e.target.value as typeof f.about)} options={[{ value: '', name: 'Choose' }, ...options(about)]} problem={saving.at('about')} />
        {f.about === 'person' && <FindField label="Member of staff" required value={person} onChange={setPerson} find={findStaff} problem={saving.at('person_id')} hint="This person does not see the complaint" />}
      </Fields>
      <TextArea label="What happened, in the words of the client" required maxLength={2000} value={f.said} onChange={(e) => set('said', e.target.value)} problem={saving.at('said')} />
      <Fields>
        <FilesField label="Papers" value={files} onChange={setFiles} problem={saving.within('files')} />
        <SelectField label="Answer by" required value={f.way} onChange={(e) => set('way', e.target.value as typeof f.way)} options={options(ways)} hint="How the client wants the answer" />
        <SelectField label="Who answers it" required value={owner} disabled={!owners.length} onChange={(e) => set('owner', e.target.value)} options={owners.length ? owners.map((o) => ({ value: o.id, name: o.name })) : [{ value: '', name: client ? 'Nobody can answer complaints of this office' : 'Choose the client first' }]} problem={saving.at('owner_id') ?? people.problem?.text} />
      </Fields>
    </Form>
  );
}
