'use client';

import Link from 'next/link';
import { useState } from 'react';
import { CheckField, Chip, Fields, Note, PageHead, SelectField, Table, Tabs, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { corrected } from '@binas/staff-web/correcting';
import { useForm, useFresh, useLoad, useSaving } from '@binas/staff-web/data';
import { useChart, type Account } from '@binas/staff-web/ledger';
import { newId } from '@binas/staff-web/new-id';
import { Form, fullDay, Loaded, SentForApproval } from '@binas/staff-web/parts';
import { useGo } from '@binas/staff-web/portal';
import { emptyPart, Parts, percent, ratiosHome, ratioStates, rule, type RatioInput } from '../../authority';

const right = 'authority.ratio.save';

export function RatioPage({ id }: { id: string }) {
  const list = useLoad('ratios', (signal) => core.GET('/authority/ratios', { signal }));
  useFresh(list.again);
  const chart = useChart();
  const [tab, setTab] = useState(() => (corrected(right) ? 1 : 0));
  return (
    <Loaded from={list}>{({ items, currency }) => {
      const found = items.find((r) => r.id === id);
      if (!found && id !== 'new') return <Note tone="bad">This ratio does not exist.</Note>;
      const form = <Loaded from={chart}>{({ items: accounts }) => <Edit key={found?.content.version} id={found?.id} of={found?.content} accounts={accounts} done={list.again} />}</Loaded>;
      return (
        <>
          <PageHead title={found?.content.name ?? 'New ratio'} crumb={<><Link href={ratiosHome}>Limits and ratios</Link> / {found ? rule(found.content) : 'New'}</>} />
          {found?.waits && <Note tone="wait"><SentForApproval of={found.waits} /></Note>}
          {found ? <Tabs label="Ratio" open={tab} onOpen={setTab} items={[{ name: 'Day by day', content: <Days id={id} currency={currency} /> }, { name: 'How it is made', content: form }]} /> : form}
        </>
      );
    }}</Loaded>
  );
}

function Days({ id, currency }: { id: string; currency: string }) {
  const days = useLoad(`days ${id}`, (signal) => core.GET('/authority/ratios/{id}/days', { params: { path: { id } }, signal }));
  return (
    <Table label="Day by day" rows={days.data?.items} rowKey={(d) => d.day} problem={days.problem?.text} empty="The first figure comes with the next day end." columns={[
      { name: 'Day', cell: (d) => fullDay(d.day) }, { name: `Upper part, ${currency}`, right: true, cell: (d) => amount(d.top) }, { name: `Lower part, ${currency}`, right: true, cell: (d) => amount(d.bottom) },
      { name: 'Ratio', right: true, cell: (d) => percent(d.percent) }, { name: 'Limit of that day', right: true, cell: (d) => percent(d.limit) }, { name: 'State', cell: (d) => <Chip tone={ratioStates[d.state][1]}>{ratioStates[d.state][0]}</Chip> },
    ]} />
  );
}

const fresh: RatioInput = { version: 0, name: '', active: true, at_least: true, limit: '', warning: '', top: [emptyPart()], bottom: [emptyPart()], basis: '' };

function Edit({ id: known, of = fresh, accounts, done }: { id?: string; of?: Schemas['RatioInput']; accounts: Account[]; done: () => void }) {
  const [id] = useState(known ?? newId);
  const go = useGo();
  const { f, set } = useForm(of, right);
  const saving = useSaving(right);
  const field = (name: 'name' | 'limit' | 'warning' | 'basis') => ({ required: true, value: f[name], onChange: (e: { target: { value: string } }) => set(name, e.target.value), problem: saving.at(name) });
  return (
    <Form right={right} saving={saving} fields={['name', 'limit', 'warning', 'basis', 'top.', 'bottom.']} onSave={async () => {
      const empty = (['name', 'limit', 'warning', 'basis'] as const).find((n) => !f[n].trim());
      if (empty) return saving.miss(empty);
      const body = { ...f, version: of.version };
      if (await saving.save(known ? body : { id, ...body }, (header) => core.PUT('/authority/ratios/{id}', { params: { path: { id }, header }, body }))) { if (known) done(); else go(`${ratiosHome}/${id}`); }
    }}>
      <Fields>
        <TextField label="Name" maxLength={100} {...field('name')} />
        <SelectField label="Rule" value={String(f.at_least)} onChange={(e) => set('at_least', e.target.value === 'true')} options={[{ value: 'true', name: 'Not below the limit' }, { value: 'false', name: 'Not above the limit' }]} />
        <TextField label="Limit" inputMode="decimal" hint="Percent" {...field('limit')} />
        <TextField label="Warning at" inputMode="decimal" hint="Percent, before the limit is reached" {...field('warning')} />
        <TextField label="Where the limit stands" wide maxLength={300} hint="Such as the number of the directive" {...field('basis')} />
      </Fields>
      <Parts label="Upper part" at="top" value={f.top} onChange={(v) => set('top', v)} accounts={accounts} saving={saving} />
      <Parts label="Lower part" at="bottom" value={f.bottom} onChange={(v) => set('bottom', v)} accounts={accounts} saving={saving} />
      <CheckField label="Works" checked={f.active} onChange={(e) => set('active', e.target.checked)} />
      <p className="soft">Days that are over keep the figure and the limit they had.</p>
    </Form>
  );
}
