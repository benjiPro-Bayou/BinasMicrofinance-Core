'use client';

import { useState } from 'react';
import { Button, Note, Table } from '@binas/ui-web';
import { core } from '../core';
import { useLoad, useSaving } from '../data';
import { newId } from '../new-id';
import { Form, Loaded } from '../parts';
import { FieldsOf, inWords, type Choices, type ExtraTable } from './fields';
import { begin, toSend, type Values } from './kinds';

const nothing: Choices = { accounts: [], currencies: [], funds: [], paymentTypes: [], items: {} };
/** Groups and centers use the operations of clients. */
type Of = 'offices' | 'employees' | 'clients';
const rights = { offices: 'organisation.office.save', employees: 'organisation.employee.save', clients: 'clients.client.save' };

/** The extra fields of a record, as somebody described them in "Data tables". */
export function ExtraFields({ of, id }: { of: Of; id: string }) {
  const tables = useLoad(`extra ${of} ${id}`, (signal) => core.GET(`/${of}/{id}/extra-fields` as '/offices/{id}/extra-fields', { params: { path: { id } }, signal }));
  return <Loaded from={tables}>{({ items }) => (items.length ? <>{items.map((t) => <OneTable key={t.id} table={t} of={of} id={id} again={tables.again} />)}</> : <Note>There are no extra fields. They are made under System, Data tables.</Note>)}</Loaded>;
}

function OneTable({ table, of, id, again }: { table: ExtraTable; of: Of; id: string; again: () => void }) {
  const [open, setOpen] = useState<string>();
  const form = (row: string) => {
    const now = table.rows.find((r) => r.id === row);
    return <RowForm key={`${row} ${now?.version}`} table={table} of={of} id={id} row={row} now={now} done={() => { setOpen(undefined); again(); }} onCancel={table.many ? () => setOpen(undefined) : undefined} />;
  };
  if (!table.many) return form(id);
  return (
    <>
      <Table label={table.name} rows={table.rows} rowKey={(r) => r.id} columns={[
        ...table.fields.map((f) => ({ name: f.label, cell: (r: ExtraTable['rows'][number]) => inWords(f, r.content[f.name], {}) })),
        { name: '', cell: (r) => <Button onClick={() => setOpen(r.id)}>Edit</Button> },
      ]} />
      {open ? form(open) : <div className="row"><Button onClick={() => setOpen(newId())}>Add to {table.name}</Button></div>}
    </>
  );
}

function RowForm({ table, of, id, row, now, done, onCancel }: { table: ExtraTable; of: Of; id: string; row: string; now?: ExtraTable['rows'][number]; done: () => void; onCancel?: () => void }) {
  const [values, setValues] = useState<Values>(() => ({ ...begin(table.fields), ...now?.content }));
  const saving = useSaving();
  return (
    <Form title={table.name} right={rights[of]} saving={saving} fields={table.fields.map((f) => `content.${f.name}`)} onCancel={onCancel} onSave={async () => {
      const body = { content: toSend(table.fields, values), version: now?.version ?? 0 };
      if (await saving.save({ table: table.id, row, ...body }, (header) => core.PUT(`/${of}/{id}/extra-fields/{table}/{row}` as '/offices/{id}/extra-fields/{table}/{row}', { params: { path: { id, table: table.id, row }, header }, body }))) done();
    }}>
      <FieldsOf fields={table.fields} values={values} onChange={setValues} path="content." at={saving.at} choices={nothing} />
    </Form>
  );
}
