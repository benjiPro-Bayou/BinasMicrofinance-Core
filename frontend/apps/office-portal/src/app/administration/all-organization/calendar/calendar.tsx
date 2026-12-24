'use client';

import { useState } from 'react';
import { Button, CheckField, Chip, Fields, FindField, PageHead, Pager, SelectField, Table, Tabs, TextArea, TextField, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '../../../../core';
import { findOffices, useForm, useLoad, usePages, useSaving } from '../../../../shared/data';
import { Form, fullDay, Loaded } from '../../../../shared/parts';
import { newId } from '../../../../shared/new-id';
import { Can } from '../../../../shared/me';

type Holiday = Schemas['Holiday'];
const moves: Record<Schemas['HolidayMove'], string> = { next_working_day: 'Next working day', next_installment: 'Next installment date', chosen_date: 'A chosen date' };

export function Calendar() {
  const [open, setOpen] = useState(0);
  const [edit, setEdit] = useState<Holiday>();
  const [round, setRound] = useState(0);
  const go = (at: number, holiday?: Holiday) => { setEdit(holiday); setOpen(at); };
  return (
    <>
      <PageHead title="Working days and holidays" crumb="All organization"><Can make="organisation.holiday.save"><Button look="main" onClick={() => go(1)}>New holiday</Button></Can></PageHead>
      <Tabs label="Calendar" open={open} onOpen={(at) => go(at)} items={[
        { name: 'Holidays', content: <Holidays edit={(h) => go(1, h)} /> },
        { name: edit ? 'Edit holiday' : 'New holiday', content: <HolidayForm key={`${edit?.id}${round}`} holiday={edit} done={() => { setRound(round + 1); go(0); }} /> },
        { name: 'Working days', content: <WorkingDays /> },
      ]} />
    </>
  );
}

function Holidays({ edit }: { edit: (h: Holiday) => void }) {
  const pages = usePages('holidays');
  const list = useLoad(`holidays ${pages.cursor}`, (signal) => core.GET('/holidays', { params: { query: { cursor: pages.cursor, limit: 25 } }, signal }));
  return (
    <>
      <Table label="Holidays" rows={list.data?.items} rowKey={(h) => h.id} problem={list.problem?.text} empty="No holiday from today on." columns={[
        { name: 'Holiday', cell: (h) => h.name },
        { name: 'From', cell: (h) => fullDay(h.first_day) },
        { name: 'To', cell: (h) => fullDay(h.last_day) },
        { name: 'Payments move to', cell: (h) => h.chosen_date ? fullDay(h.chosen_date) : moves[h.moves_to] },
        { name: 'Office and all below', cell: (h) => h.office.name },
        { name: 'Status', cell: (h) => h.status === 'active' ? <Chip tone="good">Active</Chip> : <Chip tone="off">Inactive</Chip> },
        { name: '', cell: (h) => <button type="button" className="text-button" aria-label={`Edit ${h.name}`} onClick={() => edit(h)}>Edit</button> },
      ]} />
      {list.data && (pages.previous || list.data.next) && <Pager from={pages.page * 25 + 1} shown={list.data.items.length} count={list.data.next ? undefined : pages.page * 25 + list.data.items.length} thing="holidays"
        onPrevious={pages.previous} onNext={pages.next(list.data.next)} />}
    </>
  );
}

function HolidayForm({ holiday: h, done }: { holiday?: Holiday; done: () => void }) {
  const [id] = useState(() => h?.id ?? newId());
  const { f, set } = useForm({
    name: h?.name ?? '', description: h?.description ?? '', first_day: h?.first_day ?? '', last_day: h?.last_day ?? '', moves_to: h?.moves_to ?? ('next_working_day' as Holiday['moves_to']),
    chosen_date: h?.chosen_date ?? '', status: h?.status ?? ('active' as const), office: h?.office as Choice | undefined,
  }, 'organisation.holiday.save');
  const saving = useSaving();
  const { at } = saving;
  return (
    <Form right="organisation.holiday.save" saving={saving} fields={['name', 'first_day', 'last_day', 'chosen_date', 'office_id']} onSave={async () => {
      const { office, chosen_date, ...rest } = f;
      const body = { ...rest, version: h?.version ?? 0, last_day: f.last_day || f.first_day, office_id: office?.id ?? '', chosen_date: f.moves_to === 'chosen_date' && chosen_date ? chosen_date : undefined };
      if (await saving.save({ id, ...body }, (header) => core.PUT('/holidays/{id}', { params: { path: { id }, header }, body }))) done();
    }}>
      <Fields>
        <TextField label="Name" required maxLength={80} value={f.name} onChange={(e) => set('name', e.target.value)} problem={at('name')} />
        <TextField label="From" type="date" required value={f.first_day} onChange={(e) => set('first_day', e.target.value)} problem={at('first_day')} />
        <TextField label="To" type="date" hint="Empty for one day" value={f.last_day} onChange={(e) => set('last_day', e.target.value)} problem={at('last_day')} />
        <SelectField label="Payments move to" value={f.moves_to} onChange={(e) => set('moves_to', e.target.value as Holiday['moves_to'])} options={Object.entries(moves).map(([value, name]) => ({ value, name }))} />
        {f.moves_to === 'chosen_date' && <TextField label="Chosen date" type="date" required value={f.chosen_date} onChange={(e) => set('chosen_date', e.target.value)} problem={at('chosen_date')} />}
        <FindField label="Office" required hint="This office and all offices below it. Head office means everybody" value={f.office} onChange={(c) => set('office', c)} find={findOffices} problem={at('office_id')} />
        {h && <SelectField label="Status" value={f.status} onChange={(e) => set('status', e.target.value as 'active')} options={[{ value: 'active', name: 'Active' }, { value: 'inactive', name: 'Inactive' }]} />}
        <TextArea label="Description" maxLength={200} value={f.description} onChange={(e) => set('description', e.target.value)} />
      </Fields>
    </Form>
  );
}

function WorkingDays() {
  const list = useLoad('countries', (signal) => core.GET('/countries', { signal }));
  const [code, setCode] = useState('');
  return (
    <Loaded from={list}>
      {({ items }) => {
        const c = items.find((x) => x.code === code) ?? items[0];
        return (
          <>
            {items.length > 1 && <SelectField label="Country" value={c?.code} onChange={(e) => setCode(e.target.value)} options={items.map((x) => ({ value: x.code, name: x.name }))} />}
            {c && <Week key={`${c.code}${c.version}`} country={c} again={list.again} />}
          </>
        );
      }}
    </Loaded>
  );
}

const days = ['Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday', 'Sunday'];
function Week({ country: c, again }: { country: Schemas['Country']; again: () => void }) {
  const { f, set } = useForm(c.rules);
  const saving = useSaving();
  return (
    <Form right="organisation.country.save" title={`Working days in ${c.name}`} saving={saving} fields={[]} onSave={async () => {
      const body = { version: c.version, name: c.name, base_currency: c.base_currency, status: c.status, rules: f };
      if (await saving.save({ code: c.code, ...body }, (header) => core.PUT('/countries/{country}', { params: { path: { country: c.code }, header }, body }))) again();
    }}>
      <div className="row">
        {days.map((d, i) => <CheckField key={d} label={d} checked={f.working_days[i] ?? false} onChange={(e) => set('working_days', f.working_days.map((w, n) => n === i ? e.target.checked : w))} />)}
      </div>
      <Fields>
        <SelectField label="Payments due on a day off" value={f.day_off} onChange={(e) => set('day_off', e.target.value as typeof f.day_off)}
          options={[{ value: 'next_working_day', name: 'Next working day' }, { value: 'same_day', name: 'Same day' }, { value: 'previous_working_day', name: 'Previous working day' }]} />
        <CheckField label="Extend daily loans" checked={f.extend_daily_loans} onChange={(e) => set('extend_daily_loans', e.target.checked)} />
      </Fields>
    </Form>
  );
}
