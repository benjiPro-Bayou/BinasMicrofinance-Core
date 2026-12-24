'use client';

import { Card, Note, TextArea } from '@binas/ui-web';
import { core } from '@binas/staff-web/core';
import { useForm, useLoad, usePages, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { Form, fullTime, Loaded, NewestFirst } from '@binas/staff-web/parts';

const right = 'clients.note.add';

/** What people wrote about a client, a group or a center. A note is never changed. */
export function Notes({ id }: { id: string }) {
  const may = useRights().makes(right);
  const pages = usePages(id);
  const list = useLoad(`notes ${id} ${pages.cursor}`, (signal) => core.GET('/clients/{id}/notes', { params: { path: { id }, query: { cursor: pages.cursor, limit: 25 } }, signal }));
  return (
    <>
      {may && <NewNote id={id} done={list.again} />}
      <Loaded from={list}>{({ items, next }) => (items.length === 0 ? <Note>There are no notes yet.</Note> : (
        <Card title="Notes">
          <ul className="notices">{items.map((n) => <li key={n.id}><p style={{ whiteSpace: 'pre-line' }}>{n.text}</p><span className="soft">{n.by}, {fullTime(n.at)}</span></li>)}</ul>
          {(next || pages.previous) && <NewestFirst pages={pages} next={next} />}
        </Card>
      ))}</Loaded>
    </>
  );
}

function NewNote({ id, done }: { id: string; done: () => void }) {
  const { f, set } = useForm({ text: '' }, right);
  const saving = useSaving();
  return (
    <Form title="New note" right={right} atOnce action="Add the note" saving={saving} fields={['text']} onSave={async () => {
      if (await saving.save({ id, ...f }, (header) => core.POST('/clients/{id}/notes', { params: { path: { id }, header }, body: f }))) { set('text', ''); done(); }
    }}>
      <TextArea label="Text" required maxLength={2000} value={f.text} onChange={(e) => set('text', e.target.value)} problem={saving.at('text')} hint="Everybody who may see this client can read it. A note cannot be changed later." />
    </Form>
  );
}
