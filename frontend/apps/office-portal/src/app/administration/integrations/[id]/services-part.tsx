'use client';

import { useState } from 'react';
import { Button, CheckField, Fields, Note, SelectField, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import type { Saving } from '@binas/staff-web/data';
import { changes, channels, directions, named, ours, reads, results, services, ways, type Service } from '../words';

const fresh = (service: Service['service']): Service => ({ service, on: true, direction: ways[service][0]!, channels: [], method: 'POST', path: '/', fields: [], reads: [], answers: [] });
const own = 'fixed value';

/** What the partner can do, and how each message and its answer look. */
export function ServicesPart({ of: list, files, change, saving }: { of: Service[]; files: boolean; change: (next: Service[]) => void; saving: Saving }) {
  const [open, setOpen] = useState(0);
  const left = named(services).filter((s) => !list.some((x) => x.service === s.value));
  const s = list[open];
  const set = (next: Partial<Service>) => change(list.map((x, i) => (i === open ? { ...x, ...next } : x)));
  return (
    <>
      <Fields>
        {s && <SelectField label="Service" value={String(open)} onChange={(e) => setOpen(Number(e.target.value))} options={list.map((x, i) => ({ value: String(i), name: `${services[x.service]}${x.on ? '' : ', off'}` }))} />}
        {left.length > 0 && <SelectField label="Add a service" value="" onChange={(e) => { if (!e.target.value) return; change([...list, fresh(e.target.value as Service['service'])]); setOpen(list.length); }} options={[{ value: '', name: 'Choose' }, ...left]} />}
      </Fields>
      {!s && <Note>No service yet.</Note>}
      {s && <One key={s.service} of={s} files={files} set={set} at={(path) => saving.at(`settings.services.${open}.${path}`)} remove={() => { change(list.filter((_, i) => i !== open)); setOpen(0); }} />}
    </>
  );
}

function One({ of: s, files, set, at, remove }: { of: Service; files: boolean; set: (next: Partial<Service>) => void; at: (path: string) => string | undefined; remove: () => void }) {
  const row = <K extends 'fields' | 'reads' | 'answers'>(list: K, n: number, next: Partial<Service[K][number]>) => set({ [list]: s[list].map((x, i) => (i === n ? { ...x, ...next } : x)) });
  const drop = (list: 'fields' | 'reads' | 'answers', n: number) => <Button aria-label={`Remove ${{ fields: 'field', reads: 'answer field', answers: 'answer code' }[list]} ${n + 1}`} onClick={() => set({ [list]: (s[list] as unknown[]).filter((_, i) => i !== n) })}>Remove</Button>;
  const way = ways[s.service];
  return (
    <>
      <CheckField label="On" checked={s.on} onChange={(e) => set({ on: e.target.checked })} />
      <Fields>
        <SelectField label="Direction" value={s.direction} disabled={way.length === 1} onChange={(e) => set({ direction: e.target.value as Service['direction'] })} options={way.map((value) => ({ value, name: directions[value] }))} problem={at('direction')} hint="Seen from the account of our client" />
        {!files && <SelectField label="Method" value={s.method} onChange={(e) => set({ method: e.target.value })} options={['GET', 'POST', 'PUT'].map((value) => ({ value, name: value }))} problem={at('method')} />}
        <TextField label="Path" maxLength={200} value={s.path} onChange={(e) => set({ path: e.target.value.trim() })} problem={at('path')} hint={files ? (s.service === 'status' ? 'Of the file to read, such as /out/{first_reference}.csv' : 'Of the file we leave, such as /in/{reference}.csv') : 'Added to the address. {reference} stands for our reference'} />
        {files && ['send', 'bill', 'reverse'].includes(s.service) && <TextField label="Path of the answer" maxLength={200} value={s.answer_path ?? ''} onChange={(e) => set({ answer_path: e.target.value.trim() || undefined })} problem={at('answer_path')} hint="Where the partner leaves it, such as /out/{reference}.csv" />}
      </Fields>
      {(s.direction === 'debit' || s.direction === 'both') && (
        <fieldset><legend>Where clients can use it</legend>
          {named(channels as Record<Schemas['PayChannel'], string>).map(({ value, name }) => (
            <CheckField key={value} label={name} checked={s.channels.includes(value)} onChange={(e) => set({ channels: e.target.checked ? [...s.channels, value] : s.channels.filter((c) => c !== value) })} />
          ))}
          {at('channels') && <Note tone="bad">{at('channels')}</Note>}
        </fieldset>
      )}
      <h3>Fields we send</h3>
      {s.fields.map((f, n) => (
        <Fields key={n}>
          <SelectField label={`Our field ${n + 1}`} value={f.ours ?? own} onChange={(e) => row('fields', n, e.target.value === own ? { ours: undefined, fixed: '' } : { ours: e.target.value as NonNullable<typeof f.ours>, fixed: undefined })} options={[...named(ours), { value: own, name: 'A fixed value' }]} />
          {f.ours === undefined ? <TextField label={`Fixed value ${n + 1}`} maxLength={200} value={f.fixed ?? ''} onChange={(e) => row('fields', n, { fixed: e.target.value })} />
            : <SelectField label={`Change ${n + 1}`} value={f.change ?? 'none'} onChange={(e) => row('fields', n, { change: e.target.value as NonNullable<typeof f.change> })} options={named(changes)} />}
          <TextField label={`Partner field ${n + 1}`} required maxLength={200} value={f.theirs} onChange={(e) => row('fields', n, { theirs: e.target.value.trim() })} problem={at(`fields.${n}.theirs`)} />
          {drop('fields', n)}
        </Fields>
      ))}
      <div className="row"><Button onClick={() => set({ fields: [...s.fields, { ours: 'reference', theirs: '' }] })}>Add a field</Button></div>
      <h3>Fields we read from the answer</h3>
      {s.reads.map((r, n) => (
        <Fields key={n}>
          <SelectField label={`What we read ${n + 1}`} value={r.what} onChange={(e) => row('reads', n, { what: e.target.value as typeof r.what })} options={named(reads)} />
          <TextField label={`Where it stands ${n + 1}`} required maxLength={200} value={r.theirs} onChange={(e) => row('reads', n, { theirs: e.target.value.trim() })} problem={at(`reads.${n}.theirs`)} />
          {drop('reads', n)}
        </Fields>
      ))}
      <div className="row"><Button onClick={() => set({ reads: [...s.reads, { what: 'code', theirs: '' }] })}>Add a field to read</Button></div>
      <h3>What the answer codes mean</h3>
      {s.answers.map((a, n) => (
        <Fields key={n}>
          <TextField label={`Code ${n + 1}`} required maxLength={60} value={a.theirs} onChange={(e) => row('answers', n, { theirs: e.target.value.trim() })} problem={at(`answers.${n}.theirs`)} />
          <SelectField label={`Means ${n + 1}`} value={a.result} onChange={(e) => row('answers', n, { result: e.target.value as typeof a.result })} options={named(results)} />
          <TextField label={`Client sees ${n + 1}`} maxLength={100} value={a.why ?? ''} onChange={(e) => row('answers', n, { why: e.target.value || undefined })} />
          {drop('answers', n)}
        </Fields>
      ))}
      <div className="row"><Button onClick={() => set({ answers: [...s.answers, { theirs: '', result: 'failed' }] })}>Add a code</Button></div>
      <p className="soft">Any other code counts as unknown: the money stays on hold and we ask again.</p>
      <div className="row"><Button look="danger" onClick={remove}>Remove this service</Button></div>
    </>
  );
}
