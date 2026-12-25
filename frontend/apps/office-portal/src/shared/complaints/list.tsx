'use client';

import Link from 'next/link';
import { useSearchParams } from 'next/navigation';
import { useState } from 'react';
import { ButtonLink, Chip, Fields, Figures, FindField, PageHead, SearchBox, SelectField, Table, Tabs, TextField, Tools, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { corrected } from '@binas/staff-web/correcting';
import { findOffices, useCalm, useForm, useFresh, useLoad, usePages, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { Form, fullDay, Loaded, NewestFirst } from '@binas/staff-web/parts';
import { some } from '@binas/staff-web/requests';
import { about, came, home, options, results, stateOf } from './words';

type Which = 'open' | 'mine' | 'late' | 'answered';
const lists: Record<Which, string> = { open: 'All open', mine: 'Mine to answer', late: 'Late', answered: 'Answered' };

export function Complaints() {
  const { makes, sees } = useRights();
  const [open, setOpen] = useState(() => (corrected('complaints.rule.save') ? 1 : 0));
  const { data: n, again } = useLoad('complaint numbers', (signal) => core.GET('/complaints/numbers', { signal }));
  useFresh(again);
  const list = <List />;
  return (
    <>
      <PageHead title="Complaints" crumb="Clients">{makes('complaints.complaint.take') && <ButtonLink look="main" href={`${home}/new`}>New complaint</ButtonLink>}</PageHead>
      <Figures items={[
        { name: 'Open', value: n ? String(n.open) : '…' },
        { name: 'Yours to answer', value: n ? String(n.mine) : '…' },
        { name: 'Late answers', value: n ? String(n.late) : '…' },
        { name: 'Answered this month', value: n ? String(n.answered) : '…', note: n?.days === undefined ? undefined : `${some(n.days, 'day')} on average` },
      ]} />
      {sees('complaints.rule.view') ? <Tabs label="Complaints" open={open} onOpen={setOpen} items={[{ name: 'Complaints', content: list }, { name: 'Days to answer', content: <Rule /> }]} /> : list}
      <p className="soft">Nobody gets, sees or checks a complaint about themselves.</p>
    </>
  );
}

function List() {
  const client = useSearchParams().get('client') ?? undefined;
  const [text, setText] = useState('');
  const [which, setWhich] = useState<Which>('open');
  const [kind, setKind] = useState<Schemas['ComplaintAbout'] | ''>('');
  const [office, setOffice] = useState<Choice>();
  const query = { list: which, search: useCalm(text) || undefined, about: kind || undefined, office: office?.id, client, limit: 25 };
  const key = JSON.stringify(query);
  const pages = usePages(key);
  const list = useLoad(`${key}${pages.cursor}`, (signal) => core.GET('/complaints', { params: { query: { ...query, cursor: pages.cursor } }, signal }));
  return (
    <>
      <Tools>
        <SearchBox label="Number or client" value={text} onChange={setText} />
        <SelectField hideLabel label="Which" value={which} onChange={(e) => setWhich(e.target.value as Which)} options={options(lists)} />
        <SelectField hideLabel label="About" value={kind} onChange={(e) => setKind(e.target.value as typeof kind)} options={[{ value: '', name: 'About anything' }, ...options(about)]} />
        <FindField hideLabel label="Office" placeholder="All offices" value={office} onChange={setOffice} find={findOffices} />
      </Tools>
      <Table label="Complaints" rows={list.data?.items} rowKey={(c) => c.id} problem={list.problem?.text} empty="No complaint fits this search." columns={[
        { name: 'Number', cell: (c) => <Link href={`${home}/${c.id}`} className="num">{c.number}</Link> },
        { name: 'Client', cell: (c) => c.client.name },
        { name: 'About', cell: (c) => about[c.about] },
        { name: 'Came by', cell: (c) => came[c.came] },
        { name: 'Office', cell: (c) => c.office.name },
        which === 'answered' ? { name: 'Answered on', cell: (c) => c.answered_on && fullDay(c.answered_on) } : { name: 'Answer until', cell: (c) => fullDay(c.due_on) },
        { name: 'Who answers', cell: (c) => c.owner.name },
        { name: 'State', cell: (c) => { const [name, tone] = c.result ? results[c.result] : stateOf(c); return <Chip tone={tone}>{name}</Chip>; } },
      ]} />
      {list.data && <NewestFirst pages={pages} next={list.data.next} order={which === 'answered' ? undefined : 'Those to answer first on top'} />}
    </>
  );
}

const right = 'complaints.rule.save';
function Rule() {
  const rule = useLoad('complaint rule', (signal) => core.GET('/complaints/rule', { signal }));
  return <Loaded from={rule}>{(r) => <Days key={r.version} of={r} done={rule.again} />}</Loaded>;
}
function Days({ of, done }: { of: Schemas['ComplaintRule']; done: () => void }) {
  const { f, set } = useForm({ days: String(of.days) }, right);
  const saving = useSaving(right);
  return (
    <Form title="Days to answer" right={right} saving={saving} fields={['days']} onSave={async () => {
      const body = { version: of.version, days: Number(f.days) };
      if (!Number.isInteger(body.days) || body.days < 1) return saving.miss('days');
      if (await saving.save(body, (header) => core.PUT('/complaints/rule', { params: { header }, body }))) done();
    }}>
      <Fields><TextField label="Working days" inputMode="numeric" required value={String(f.days)} onChange={(e) => set('days', e.target.value)} problem={saving.at('days')} hint="They begin on the day after the complaint. Days off of the office do not count" /></Fields>
      <p className="soft">Complaints that are written down already keep their last day.</p>
    </Form>
  );
}

