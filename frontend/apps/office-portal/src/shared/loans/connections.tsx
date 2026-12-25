'use client';

import { useState } from 'react';
import { Button, Chip, Fields, FindField, Note, SelectField, Table, TextField, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { clientsOf, findClients } from '@binas/staff-web/clients/find';
import { core } from '@binas/staff-web/core';
import { corrected, keyAfter } from '@binas/staff-web/correcting';
import { useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { newId } from '@binas/staff-web/new-id';
import { Form, fullDay, Loaded, SentForApproval } from '@binas/staff-web/parts';
import { whys } from '@binas/staff-web/loans/words';

type One = Schemas['ClientConnection'];
type Why = Schemas['ClientConnectionWhy'];
const right = 'loans.connection.save';

/** Who counts as one borrower with a client. */
export function Connections() {
  const back = corrected(right);
  const start = useLoad('connected first', async () => ({ data: await clientsOf([keyAfter(back?.address, 'clients'), back?.content.with_id as string | undefined].flatMap((id) => id ?? [])) }));
  return <Loaded from={start}>{([client, other]) => <Chosen first={client} other={other} />}</Loaded>;
}

function Chosen({ first, other }: { first?: Choice; other?: Choice }) {
  const [client, setClient] = useState(first);
  return (
    <>
      <Fields><FindField label="Client" value={client} onChange={setClient} find={findClients()} hint="Connected clients share one lending limit" /></Fields>
      {client && <Of key={client.id} client={client} other={client.id === first?.id ? other : undefined} />}
    </>
  );
}

function Of({ client, other }: { client: Choice; other?: Choice }) {
  const list = useLoad(`connections ${client.id}`, (signal) => core.GET('/clients/{id}/connections', { params: { path: { id: client.id } }, signal }));
  const may = useRights().makes(right);
  const [edit, setEdit] = useState(() => keyAfter(corrected(right)?.address, 'connections'));
  return (
    <Loaded from={list}>{({ items, together, works_here, waits }) => (
      <>
        {waits && <Note tone="wait"><SentForApproval of={waits} /></Note>}
        {works_here && <Note>{client.name} works here or is a director. Loans count in the limit for staff and directors.</Note>}
        <Table label="Connections" rows={items} rowKey={(c) => c.id} empty={`${client.name} is connected with nobody.`} columns={[
          { name: 'With', cell: (c) => c.with?.name ?? 'The institution' }, { name: 'Why', cell: (c) => <Chip>{whys[c.why]}</Chip> }, { name: 'Note', cell: (c) => c.note }, { name: 'Since', cell: (c) => fullDay(c.since) },
          { name: '', cell: (c) => may && <Button aria-label={`End the connection with ${c.with?.name ?? 'the institution'}`} onClick={() => setEdit(c.id)}>End</Button> },
        ]} />
        {together.length > 0 && <Note>One borrower for the limits: {[client.name, ...together.map((t) => t.name)].join(', ')}.</Note>}
        {edit ? <Fill key={edit} client={client} id={edit} now={items.find((c) => c.id === edit)} other={other} close={() => setEdit(undefined)} done={() => { setEdit(undefined); list.again(); }} />
          : may && <div className="row"><Button onClick={() => setEdit(newId())}>Add a connection</Button></div>}
      </>
    )}</Loaded>
  );
}

function Fill({ client, id, now, other, close, done }: { client: Choice; id: string; now?: One; other?: Choice; close: () => void; done: () => void }) {
  const { f, set } = useForm<{ why: Why; note: string }>({ why: now?.why ?? 'family', note: now?.note ?? '' }, right, id);
  const [chosen, setChosen] = useState(other);
  const saving = useSaving(undefined, id);
  return (
    <Form title={now ? `End the connection with ${now.with?.name ?? 'the institution'}` : 'New connection'} right={right} saving={saving} fields={['with_id', 'why', 'note']} onCancel={close} onSave={async () => {
      const body = { version: now?.version ?? 0, why: f.why, with_id: now?.with?.id ?? (f.why === 'director' ? undefined : chosen?.id), note: f.note.trim() || undefined, ended: now !== undefined };
      if (await saving.save({ id, ...body }, (header) => core.PUT('/clients/{id}/connections/{connection}', { params: { path: { id: client.id, connection: id }, header }, body }))) done();
    }}>
      {now ? <Note>From then on their loans count apart. The past stays readable in the audit trail.</Note> : (
        <Fields>
          <SelectField label="Why" required value={f.why} onChange={(e) => set('why', e.target.value as Why)} problem={saving.at('why')} options={Object.entries(whys).map(([value, name]) => ({ value, name }))} />
          {f.why !== 'director' && <FindField label="Connected with" required value={chosen} onChange={setChosen} find={findClients()} problem={saving.at('with_id')} />}
          <TextField label="Note" maxLength={200} value={f.note} onChange={(e) => set('note', e.target.value)} problem={saving.at('note')} />
        </Fields>
      )}
    </Form>
  );
}
