'use client';

import { useState } from 'react';
import { Fields, Note, PageHead, SelectField, Table, Tabs, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { typed } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { useForm, useSaving } from '@binas/staff-web/data';
import { Form, fullDay, Loaded } from '@binas/staff-web/parts';
import { CashierForm } from '../../../shared/cash/cashier-form';
import { tabOf, useDrawers, useOffice } from '../../../shared/cash/data';
import { DrawerState } from '../../../shared/cash/drawer-table';
import { OfficeTools } from '../../../shared/cash/lists';
import { CurrencyField, firstOf } from '../../../shared/cash/notes';

type List = Schemas['CashDrawerList'];

export function Cashiers() {
  const { office, choose } = useOffice();
  const list = useDrawers(office?.id);
  const [at, setAt] = useState(() => tabOf(['', 'cash.vault.give', 'cash.drawer.assign']));
  return (
    <>
      <PageHead title="Cashiers" crumb={office?.name} />
      <OfficeTools office={office} choose={choose} />
      <Tabs label="Cashiers" open={at} onOpen={setAt} items={[
        { name: 'Today', content: <Today from={list} /> },
        { name: 'Give cash', content: <Loaded from={list}>{(l) => <GiveCash key={office?.id} office={office?.id ?? ''} list={l} />}</Loaded> },
        { name: 'Assign a cashier', content: <Loaded from={list}>{(l) => {
          const active = l.items.filter((d) => d.status === 'active');
          return active.length === 0 ? <Note>This office has no drawer yet. Add one at Tellers.</Note> : <CashierForm key={office?.id} drawers={active} office={office?.id ?? ''} done={list.again} />;
        }}</Loaded> },
      ]} />
    </>
  );
}

function Today({ from }: { from: ReturnType<typeof useDrawers> }) {
  const rows = from.data?.items.flatMap((d) => d.cashiers.map((c) => ({ ...c, drawer: d })));
  return (
    <Table label="Cashiers of today" rows={rows} rowKey={(c) => c.id} problem={from.problem?.text} empty="Nobody has a drawer today." columns={[
      { name: 'Cashier', cell: (c) => c.user.name },
      { name: 'Drawer', cell: (c) => c.drawer.name },
      { name: 'From', cell: (c) => fullDay(c.starts_on) },
      { name: 'To', cell: (c) => fullDay(c.ends_on) },
      { name: 'Drawer is', cell: (c) => <DrawerState of={c.drawer} /> },
    ]} />
  );
}

const right = 'cash.vault.give';
function GiveCash({ office, list: { items, currencies } }: { office: string; list: List }) {
  const open = items.flatMap((d) => (d.turn ? [{ value: d.turn.id, name: `${d.name}, ${d.turn.cashier.name}` }] : []));
  const { f, set } = useForm({ turn_id: '', currency: firstOf(currencies), amount: '', note: '' }, right);
  const saving = useSaving();
  const to = open.some((o) => o.value === f.turn_id) ? f.turn_id : open[0]?.value;
  if (!to) return <Note>No drawer is open. A cashier opens the own drawer first.</Note>;
  return (
    <Form right={right} title="Give cash from the vault" saving={saving} fields={['turn_id', 'amount', 'note']} onSave={async () => {
      const body = { turn_id: to, currency: f.currency, amount: typed(f.amount), note: f.note.trim() || undefined };
      if (!body.amount) return saving.miss('amount');
      if (await saving.save({ office, ...body }, (header) => core.POST('/offices/{id}/vault/give', { params: { path: { id: office }, header }, body }))) set('amount', '');
    }}>
      <Fields>
        <SelectField label="To" value={to} onChange={(e) => set('turn_id', e.target.value)} options={open} problem={saving.at('turn_id')} />
        <CurrencyField currencies={currencies} value={f.currency} onChange={(c) => set('currency', c)} />
        <TextField label="Amount" required inputMode="decimal" value={f.amount} onChange={(e) => set('amount', e.target.value)} problem={saving.at('amount')} />
        <TextField label="Note" wide maxLength={300} value={f.note} onChange={(e) => set('note', e.target.value)} problem={saving.at('note')} />
      </Fields>
      <p className="soft">After the approval the cashier counts the cash and accepts it. Until then it stays in the vault.</p>
    </Form>
  );
}
