'use client';

import Link from 'next/link';
import { useState } from 'react';
import {
  Button, Card, CheckField, Chip, Fields, FindField, Note, PageHead, Pager, SearchBox, SelectField, Table, Tabs, TextField, Tools, type Choice,
} from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { findOffices, useCalm, useForm, useLoad, usePages, useSaving } from '@binas/staff-web/data';
import { Form, Loaded } from '@binas/staff-web/parts';
import { newId } from '@binas/staff-web/new-id';
import { Can } from '@binas/staff-web/me';

type Office = Schemas['Office'];
type Level = Schemas['Level'];

/** What belongs to it: the offices below, or for a branch its staff. */
const size = (o: Office) => o.offices_below > 0 ? `${o.offices_below} ${o.offices_below === 1 ? 'office' : 'offices'}` : '';

export function Offices() {
  const [open, setOpen] = useState(0);
  const levels = useLoad('levels', (signal) => core.GET('/levels', { signal }));
  return (
    <>
      <PageHead title="Offices" crumb="Organization">
        <Can make="organisation.office.save"><Button look="main" onClick={() => setOpen(1)}>New office</Button></Can>
      </PageHead>
      <Loaded from={levels}>
        {({ items }) => (
          <Tabs label="Offices" open={open} onOpen={setOpen} items={[
            { name: 'All offices', content: <List levels={items} /> },
            { name: 'New office', content: <NewOffice levels={items} /> },
            { name: 'Levels', content: <Levels levels={items} again={levels.again} /> },
            { name: 'Move an office', content: <Move /> },
          ]} />
        )}
      </Loaded>
    </>
  );
}

function List({ levels }: { levels: Level[] }) {
  const [text, setText] = useState('');
  const [below, setBelow] = useState<Choice>();
  const [level, setLevel] = useState('');
  const [status, setStatus] = useState<'open' | 'closed'>('open');
  const search = useCalm(text);
  const query = { search, below: below?.id, level: level || undefined, status, limit: 25 };
  const key = JSON.stringify(query);
  const pages = usePages(key);
  const list = useLoad(`${key}${pages.cursor}`, (signal) => core.GET('/offices', { params: { query: { ...query, cursor: pages.cursor } }, signal }));
  return (
    <>
      <Tools>
        <SearchBox label="Office name or code" value={text} onChange={setText} />
        <FindField hideLabel label="District or other office" placeholder="All districts" value={below} onChange={setBelow} find={findOffices} />
        <Filter label="Level" value={level} onChange={setLevel} options={[{ value: '', name: 'All levels' }, ...levels.map((l) => ({ value: l.id, name: l.name }))]} />
        <Filter label="Status" value={status} onChange={(v) => setStatus(v as 'open')} options={[{ value: 'open', name: 'Open' }, { value: 'closed', name: 'Closed' }]} />
      </Tools>
      <Table label="Offices" rows={list.data?.items} rowKey={(o) => o.id} problem={list.problem?.text} empty="No office fits this search." columns={[
        { name: 'Office', cell: (o) => <Link href={`/administration/offices/${o.id}`}>{o.name}</Link> },
        { name: 'Level', cell: (o) => o.level.name },
        { name: 'Belongs to', cell: (o) => o.belongs_to?.name ?? 'None' },
        { name: 'Code', cell: (o) => o.external_id },
        { name: 'Offices below', right: true, cell: size },
        { name: 'Staff', right: true, cell: (o) => o.staff },
        ...(list.data?.extra_columns ?? []).map((c) => ({ name: c.name, cell: (o: Office) => o.extra?.[c.key] })),
        { name: 'Status', cell: (o) => o.closed_on ? <Chip tone="off">Closed</Chip> : <Chip tone="good">Open</Chip> },
      ]} />
      {list.data && <Pager from={pages.page * 25 + 1} shown={list.data.items.length} count={list.data.count > 1000 ? undefined : list.data.count} thing="offices"
        onPrevious={pages.previous} onNext={pages.next(list.data.next)} />}
    </>
  );
}

const Filter = ({ label, ...rest }: { label: string; value: string; onChange: (v: string) => void; options: { value: string; name: string }[] }) => (
  <label>
    <span className="vh">{label}</span>
    <select className="input" value={rest.value} onChange={(e) => rest.onChange(e.target.value)}>{rest.options.map((o) => <option key={o.value} value={o.value}>{o.name}</option>)}</select>
  </label>
);

const empty = { name: '', external_id: '', level_id: '', opened_on: '', country_code: '', parent: undefined as Choice | undefined };

function NewOffice({ levels }: { levels: Level[] }) {
  const lowest = levels.at(-1);
  const { f, set, setForm } = useForm({ ...empty, level_id: lowest?.id ?? '' }, 'organisation.office.save');
  const [id, setId] = useState(newId);
  const countries = useLoad('countries', (signal) => core.GET('/countries', { signal }));
  const active = countries.data?.items.filter((c) => c.status === 'active') ?? [];
  const country = f.country_code || active[0]?.code || '';
  const saving = useSaving();
  const { at } = saving;
  return (
    <Form right="organisation.office.save" title="New office" saving={saving} fields={['name', 'external_id', 'level_id', 'parent_id', 'opened_on', 'country_code']} onSave={async () => {
      const body = { version: 0, name: f.name, external_id: f.external_id, level_id: f.level_id, parent_id: f.parent?.id, country_code: country, opened_on: f.opened_on, details: {} };
      if (await saving.save({ id, ...body }, (header) => core.PUT('/offices/{id}', { params: { path: { id }, header }, body }))) {
        setId(newId());
        // The next branch often belongs to the same district.
        setForm((now) => ({ ...now, name: '', external_id: '' }));
      }
    }}>
      <Fields>
        <TextField label="Office name" required maxLength={80} value={f.name} onChange={(e) => set('name', e.target.value)} problem={at('name')} />
        <SelectField label="Level" required value={f.level_id} onChange={(e) => set('level_id', e.target.value)} problem={at('level_id')}
          options={levels.filter((l) => l.position > 1).reverse().map((l) => ({ value: l.id, name: l.name }))} />
        <FindField label="Belongs to" required value={f.parent} onChange={(c) => set('parent', c)} find={findOffices} problem={at('parent_id')} />
        <TextField label="Code" required maxLength={20} hint="Short and lasting, for example ADM" value={f.external_id} onChange={(e) => set('external_id', e.target.value.toUpperCase())} problem={at('external_id')} />
        <TextField label="Opened on" type="date" required value={f.opened_on} onChange={(e) => set('opened_on', e.target.value)} problem={at('opened_on')} />
        {active.length > 1 && <SelectField label="Country" required value={country} onChange={(e) => set('country_code', e.target.value)} problem={at('country_code')}
          options={active.map((c) => ({ value: c.code, name: c.name }))} />}
      </Fields>
    </Form>
  );
}

function Levels({ levels, again }: { levels: Level[]; again: () => void }) {
  const [edit, setEdit] = useState<Level | 'new'>();
  return (
    <>
      <Note>The institution is at the top. A setting on an office works for all offices below it. New levels can be put in anywhere below the top.</Note>
      <Table label="Levels" rows={levels} rowKey={(l) => l.id} columns={[
        { name: 'Level', cell: (l) => l.name },
        { name: 'Order', right: true, cell: (l) => l.position },
        { name: 'Offices', right: true, cell: (l) => l.offices },
        { name: 'Can hold clients', cell: (l) => l.holds_clients ? 'Yes' : 'No' },
        { name: '', cell: (l) => <button type="button" className="text-button" aria-label={`Edit ${l.name}`} onClick={() => setEdit(l)}>Edit</button> },
      ]} />
      {edit
        ? <LevelForm key={edit === 'new' ? 'new' : edit.id} level={edit === 'new' ? undefined : edit} levels={levels} done={() => { setEdit(undefined); again(); }} cancel={() => setEdit(undefined)} />
        : <div className="row"><Button onClick={() => setEdit('new')}>Add a level</Button></div>}
    </>
  );
}

function LevelForm({ level, levels, done, cancel }: { level?: Level; levels: Level[]; done: () => void; cancel: () => void }) {
  const [id] = useState(() => level?.id ?? newId());
  const { f, set } = useForm({ name: level?.name ?? '', position: level?.position ?? levels.length + 1, holds_clients: level?.holds_clients ?? false }, 'organisation.level.save');
  const saving = useSaving();
  return (
    <Form right="organisation.level.save" title={level ? `Edit ${level.name}` : 'New level'} saving={saving} fields={['name', 'position']} onCancel={cancel} onSave={async () => {
      const body = { version: level?.version ?? 0, ...f };
      if (await saving.save({ id, ...body }, (header) => core.PUT('/levels/{id}', { params: { path: { id }, header }, body }))) done();
    }}>
      <Fields>
        <TextField label="Level name" required maxLength={40} value={f.name} onChange={(e) => set('name', e.target.value)} problem={saving.at('name')} />
        {!level && <SelectField label="Comes below" value={String(f.position - 1)} onChange={(e) => set('position', Number(e.target.value) + 1)} problem={saving.at('position')}
          options={levels.map((l) => ({ value: String(l.position), name: l.name }))} />}
        <CheckField label="Can hold clients" checked={f.holds_clients} disabled={f.position === 1} onChange={(e) => set('holds_clients', e.target.checked)} />
      </Fields>
    </Form>
  );
}

function Move() {
  const [office, setOffice] = useState<Choice>();
  const [parent, setParent] = useState<Choice>();
  const [from, setFrom] = useState('');
  const saving = useSaving();
  const now = useLoad(`office ${office?.id}`, async (signal): Promise<{ data?: Office; error?: unknown }> => office ? core.GET('/offices/{id}', { params: { path: { id: office.id } }, signal }) : {});
  return (
    <>
      <Form right="organisation.office.move" title="Move an office" saving={saving} fields={['id', 'parent_id', 'from']} onSave={async () => {
        if (!office || !now.data) return;
        const body = { version: now.data.version, parent_id: parent?.id ?? '', from };
        if (await saving.save({ id: office.id, ...body }, (header) => core.PUT('/offices/{id}/move', { params: { path: { id: office.id }, header }, body }))) now.again();
      }}>
        <Fields>
          <FindField label="Office" required value={office} onChange={setOffice} find={findOffices} problem={saving.at('id')}
            hint={now.data?.belongs_to && `Belongs to ${now.data.belongs_to.name}`} />
          <FindField label="New district or office above" required value={parent} onChange={setParent} find={findOffices} problem={saving.at('parent_id')} />
          <TextField label="From" type="date" required value={from} onChange={(e) => setFrom(e.target.value)} problem={saving.at('from')} />
        </Fields>
      </Form>
      {office && parent && <Card><p>From this date {office.name} gets the limits and blocks of {parent.name}. Reports of earlier dates keep the old place. To take a planned move back, choose the office it belongs to today.</p></Card>}
    </>
  );
}
