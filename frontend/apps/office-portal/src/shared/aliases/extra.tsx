'use client';

import { useState } from 'react';
import { Button, CheckField, Chip, Fields, Note, SearchBox, Table, TextArea, TextField, Tools } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { corrected } from '@binas/staff-web/correcting';
import { useCalm, useForm, useFresh, useLoad, usePages, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { Form, fullDay, NewestFirst } from '@binas/staff-web/parts';

const right = 'aliases.extra.save';
type Extra = Schemas['ExtraNumber'];

/** Numbers that all pay into this account, so that a company knows who paid. */
export function ExtraNumbers({ id, open }: { id: string; open: boolean }) {
  const { makes } = useRights();
  const [text, setText] = useState('');
  const query = { text: useCalm(text) || undefined, limit: 25 };
  const pages = usePages(JSON.stringify(query));
  const list = useLoad(`extra numbers ${id} ${JSON.stringify(query)} ${pages.cursor}`, (signal) => core.GET('/accounts/{id}/extra-numbers', { params: { path: { id }, query: { ...query, cursor: pages.cursor } }, signal }));
  useFresh(list.again);
  const [at, setAt] = useState<Extra>();
  return (
    <>
      <p className="soft">All money sent to one of these numbers comes into this account. The statement says who paid.</p>
      <Tools><SearchBox label="Number or payer" value={text} onChange={setText} /></Tools>
      <Table label="Extra numbers" rows={list.data?.items} rowKey={(x) => x.id} problem={list.problem?.text} empty="There is no extra number yet." columns={[
        { name: 'Number', cell: (x) => <span className="num">{x.number}</span> },
        { name: 'Payer', cell: (x) => <>{x.payer}{x.name && <><br /><small>{x.name}</small></>}</> },
        { name: 'Payments', right: true, cell: (x) => x.times },
        { name: `Paid${list.data ? `, ${list.data.currency}` : ''}`, right: true, cell: (x) => amount(x.paid) },
        { name: 'Last', cell: (x) => (x.last_on ? fullDay(x.last_on) : '') },
        { name: 'Status', cell: (x) => (x.active ? <Chip tone="good">In use</Chip> : <Chip tone="off">Off</Chip>) },
        ...(makes(right) ? [{ name: '', cell: (x: Extra) => <Button aria-label={`Change ${x.number}`} onClick={() => setAt(x)}>Change</Button> }] : []),
      ]} />
      {list.data && (list.data.next || pages.previous) && <NewestFirst pages={pages} next={list.data.next} order="In the order in which they were given" />}
      {at && <Change key={at.id} of={at} close={() => setAt(undefined)} done={() => { setAt(undefined); list.again(); }} />}
      {open && !at && makes(right) && <Add key={list.data?.items.length} id={id} done={list.again} />}
    </>
  );
}

/** One payer on each line: the reference, and after a comma the name. */
export const payersIn = (text: string) => text.split('\n').map((l) => l.trim()).filter(Boolean).map((l) => {
  const [payer = '', ...name] = l.split(',');
  return { payer: payer.trim(), name: name.join(',').trim() || undefined };
});

function Add({ id, done }: { id: string; done: () => void }) {
  const before = (corrected(right, '/extra-numbers')?.content as Schemas['ExtraNumbersInput'] | undefined)?.payers;
  const [text, setText] = useState(before?.map((p) => [p.payer, p.name].filter(Boolean).join(', ')).join('\n') ?? '');
  const saving = useSaving(right, '/extra-numbers');
  const payers = payersIn(text);
  const line = saving.problem?.field?.match(/^payers\.(\d+)/)?.[1];
  return (
    <Form title="Give more numbers" right={right} saving={saving} fields={['payers', 'payers.']} onSave={async () => {
      if (!payers.length) return saving.miss('payers');
      const body = { payers };
      if (await saving.save({ id, ...body }, (header) => core.POST('/accounts/{id}/extra-numbers', { params: { path: { id }, header }, body }))) { setText(''); done(); }
    }}>
      <Fields>
        <TextArea label="Payers" required rows={6} value={text} onChange={(e) => setText(e.target.value)} problem={line ? `Line ${Number(line) + 1}: ${saving.within('payers')}` : saving.at('payers')} hint="One on each line, for example: S-1042, Hanna Ayele. At most 500 at once" />
      </Fields>
      {payers.length > 0 && <p className="soft">{payers.length} {payers.length === 1 ? 'number' : 'numbers'} will be given.</p>}
    </Form>
  );
}

function Change({ of: x, close, done }: { of: Extra; close: () => void; done: () => void }) {
  const { f, set } = useForm({ name: x.name ?? '', active: x.active }, right, x.id);
  const saving = useSaving(right, x.id);
  return (
    <Form title={`${x.number}, ${x.payer}`} right={right} saving={saving} fields={['name']} onCancel={close} onSave={async () => {
      const body = { version: x.version, name: f.name.trim() || undefined, active: f.active };
      if (await saving.save({ id: x.id, ...body }, (header) => core.PUT('/extra-numbers/{id}', { params: { path: { id: x.id }, header }, body }))) done();
    }}>
      <Fields><TextField label="Name of the payer" maxLength={100} value={f.name} onChange={(e) => set('name', e.target.value)} problem={saving.at('name')} /></Fields>
      <CheckField label="Money can come with this number" checked={f.active} onChange={(e) => set('active', e.target.checked)} />
      {!f.active && <Note tone="wait">Payments to this number are refused. The number is never given to somebody else.</Note>}
    </Form>
  );
}
