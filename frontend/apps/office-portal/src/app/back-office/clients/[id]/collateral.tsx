'use client';

import { useState } from 'react';
import { Button, Chip, Fields, Figures, Note, SelectField, Table, TextArea, TextField, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount, money, typed } from '@binas/staff-web/amounts';
import { FileList, FilesField, type FileFacts } from '@binas/staff-web/clients/files';
import { core } from '@binas/staff-web/core';
import { corrected, keyAfter } from '@binas/staff-web/correcting';
import { useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { newId } from '@binas/staff-web/new-id';
import { Form, fullDay, Loaded, SentForApproval } from '@binas/staff-web/parts';

type Item = Schemas['Collateral'];
const right = 'collateral.item.save';
const units: Record<Schemas['CollateralUnit'], [one: string, many: string]> = { piece: ['piece', 'pieces'], gram: ['gram', 'grams'], square_metre: ['square metre', 'square metres'], kilogram: ['kilogram', 'kilograms'] };

/** What a client can give as security for a loan. */
export function Collateral({ id, open }: { id: string; open: boolean }) {
  const may = useRights().makes(right) && open;
  const list = useLoad(`collateral ${id}`, (signal) => core.GET('/clients/{id}/collateral', { params: { path: { id } }, signal }));
  const [edit, setEdit] = useState(() => keyAfter(corrected(right)?.address, 'collateral'));
  return (
    <Loaded from={list}>{({ items, totals, waits }) => (edit ? (
      <OneItem key={edit} client={id} id={edit} item={items.find((i) => i.id === edit)} close={() => setEdit(undefined)} done={() => { setEdit(undefined); list.again(); }} />
    ) : (
      <>
        {waits && <Note tone="wait"><SentForApproval of={waits} /></Note>}
        {totals.length > 0 && <Figures items={totals.flatMap((t) => [{ name: `Worth, ${t.currency}`, value: amount(t.value) }, { name: `Can be lent, ${t.currency}`, value: amount(t.lending) }])} />}
        <Table label="Securities" rows={items} rowKey={(i) => i.id} empty="This client has given nothing yet." columns={[
          { name: 'Thing', cell: (i) => i.name },
          { name: 'Type', cell: (i) => `${i.type.name}${i.type.quality ? `, ${i.type.quality}` : ''}` },
          { name: 'Quantity', right: true, cell: (i) => `${amount(i.quantity)} ${units[i.type.unit][i.quantity === '1' ? 0 : 1]}` },
          { name: 'Worth', right: true, cell: (i) => money({ currency: i.type.currency, amount: i.value }) },
          { name: 'Can be lent', right: true, cell: (i) => money({ currency: i.type.currency, amount: i.lending }) },
          { name: 'Valued', cell: (i) => (i.valued_on ? <>{fullDay(i.valued_on)} {i.value_over && <Chip tone="bad">Value it again</Chip>}</> : 'By the price of today') },
          { name: 'Insurance', cell: (i) => i.insurance && `${i.insurance}${i.insured_until ? `, until ${fullDay(i.insured_until)}` : ''}` },
          { name: 'Files', cell: (i) => i.files.length > 0 && <FileList from={{ client: id }} files={i.files} /> },
          { name: 'Status', cell: (i) => (i.status === 'here' ? <Chip tone="good">Here</Chip> : <><Chip tone="off">Gone</Chip> {i.reason}</>) },
          { name: '', cell: (i) => may && i.status === 'here' && <Button aria-label={`Change ${i.name}`} onClick={() => setEdit(i.id)}>Change</Button> },
        ]} />
        {may && <div className="row"><Button onClick={() => setEdit(newId())}>Add a security</Button></div>}
      </>
    ))}</Loaded>
  );
}

function OneItem({ client, id, item, close, done }: { client: string; id: string; item?: Item; close: () => void; done: () => void }) {
  const types = useLoad('collateral types', (signal) => core.GET('/collateral-types', { signal }));
  return <Loaded from={types}>{({ items }) => <Fill client={client} id={id} item={item} types={items} close={close} done={done} />}</Loaded>;
}

function Fill({ client, id, item, types, close, done }: { client: string; id: string; item?: Item; types: Schemas['CollateralType'][]; close: () => void; done: () => void }) {
  const { f, set } = useForm({
    type_id: item?.type.id ?? '', name: item?.name ?? '', quantity: item?.quantity ?? '1', valued_at: item?.valued_at ?? '', valued_on: item?.valued_on ?? '', value_until: item?.value_until ?? '',
    insurance: item?.insurance ?? '', insured_until: item?.insured_until ?? '', note: item?.note ?? '', status: item?.status ?? ('here' as const), reason: '',
  }, right, id);
  const back = corrected(right, id);
  const [files, setFiles] = useState<FileFacts[]>(() => back?.files ?? item?.files ?? []);
  const there = new Set(item?.files.map((x) => x.id));
  const saving = useSaving(undefined, id);
  const { at } = saving;
  const type = types.find((t) => t.id === f.type_id) ?? (item?.type.id === f.type_id ? item.type : undefined);
  const options: Choice[] = [...types, ...(item && !types.some((t) => t.id === item.type.id) ? [item.type] : [])].map((t) => ({ id: t.id, name: `${t.name}${t.quality ? `, ${t.quality}` : ''}` }));
  const text = (name: 'name' | 'insurance', label: string, longest: number, more?: object) => <TextField label={label} maxLength={longest} value={f[name]} onChange={(e) => set(name, e.target.value)} problem={at(name)} {...more} />;
  const day = (name: 'valued_on' | 'value_until' | 'insured_until', label: string, hint?: string) => <TextField label={label} type="date" value={f[name]} onChange={(e) => set(name, e.target.value)} problem={at(name)} hint={hint} />;
  const number = (name: 'quantity' | 'valued_at', label: string, more?: object) => <TextField label={label} inputMode="decimal" autoComplete="off" value={f[name]} onChange={(e) => set(name, typed(e.target.value))} problem={at(name)} {...more} />;
  return (
    <Form title={item ? `Change ${item.name}` : 'New security'} right={right} saving={saving} onCancel={close}
      fields={['type_id', 'name', 'quantity', 'valued_at', 'valued_on', 'value_until', 'insurance', 'insured_until', 'note', 'files', 'reason']} onSave={async () => {
        const { type_id, name, quantity, status, reason, ...rest } = f;
        const body = {
          version: item?.version ?? 0, type_id, name, quantity, status, files: files.map((x) => x.id), ...(status === 'gone' ? { reason } : {}),
          ...Object.fromEntries(Object.entries(rest).filter(([, v]) => v !== '')),
        };
        if (await saving.save({ id, ...body }, (header) => core.PUT('/clients/{id}/collateral/{item}', { params: { path: { id: client, item: id }, header }, body }))) done();
      }}>
      <Fields>
        <SelectField label="Type" required value={f.type_id} onChange={(e) => set('type_id', e.target.value)} problem={at('type_id')} options={[{ value: '', name: 'Choose' }, ...options.map((o) => ({ value: o.id, name: o.name }))]}
          hint={type && `${type.currency} ${amount(type.price)} for one ${units[type.unit][0]}, ${amount(type.share)}% of it can be lent`} />
        {text('name', 'What it is', 100, { required: true, hint: 'For example Toyota Hilux, plate 3-12345' })}
        {number('quantity', type ? `Quantity, ${units[type.unit][1]}` : 'Quantity', { required: true })}
        {number('valued_at', 'Valued at', { hint: 'Empty: quantity times the price of today' })}
        {day('valued_on', 'Valued on')}
        {day('value_until', 'Value it again by')}
        {text('insurance', 'Insurance', 200, { hint: 'Company and number' })}
        {day('insured_until', 'Insured until')}
        <FilesField label="Pictures and papers" value={files} onChange={setFiles} place={(x) => (there.has(x.id) ? { client } : 'own')} problem={at('files')} />
        {item && <SelectField label="Status" value={f.status} onChange={(e) => set('status', e.target.value as 'here')} options={[{ value: 'here', name: 'Here' }, { value: 'gone', name: 'Gone, sold or given back' }]} />}
        {f.status === 'gone' && <TextField label="Why it is gone" required maxLength={200} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={at('reason')} />}
      </Fields>
      <TextArea label="Note" maxLength={500} value={f.note} onChange={(e) => set('note', e.target.value)} problem={at('note')} />
    </Form>
  );
}
