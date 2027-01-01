'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, Card, Chip, Fields, FindField, Figures, Note, PageHead, SearchBox, SelectField, Table, Tabs, TextField, Tools, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { amount, isNothing, money, typed } from '@binas/staff-web/amounts';
import { correctedHere } from '@binas/staff-web/correcting';
import { findOffices, findStaff, useCalm, useForm, useLoad, usePages, useSaving } from '@binas/staff-web/data';
import { AccountField, CurrencyField, takes, useChart, useCurrencies, type Account } from '@binas/staff-web/ledger';
import { useRights } from '@binas/staff-web/me';
import { Form, fullDay, Loaded } from '@binas/staff-web/parts';
import { some } from '@binas/staff-web/requests';
import { OfficeOf } from '../income-statement/income-statement';

export type Item = Schemas['SuspenseItem'];
export const add = 'ledger.suspense.add';
export const directions: Record<Schemas['SuspenseDirection'], string> = { in: 'Money came in', out: 'Money went out' };
const states = { open: 'Not matched yet', late: 'Past the last day', solved: 'Matched' };
type State = keyof typeof states;

export const StateOf = ({ of: i }: { of: Item }) => (i.solved_on ? <Chip tone="good">Matched</Chip> : i.late ? <Chip tone="bad">Late</Chip> : <Chip tone="wait">Open</Chip>);

export function Suspense({ tab }: { tab?: string }) {
  const { sees } = useRights();
  const [open, setOpen] = useState<string | undefined>(tab === 'between' ? 'Between branches' : undefined);
  const tabs = [
    ...(sees('ledger.suspense.view') ? [{ name: 'Money not matched yet', content: <Items /> }] : []),
    ...(sees('ledger.statement.view') ? [{ name: 'Between branches', content: <Between /> }] : []),
  ];
  return (
    <>
      <PageHead title="Suspense" crumb="Settlement" />
      <Tabs label="Suspense" open={Math.max(0, tabs.findIndex((t) => t.name === open))} onOpen={(at) => setOpen(tabs[at]?.name)} items={tabs} />
    </>
  );
}

function Items() {
  const { makes } = useRights();
  const chart = useChart();
  const [fresh, setFresh] = useState(() => correctedHere()?.action === add);
  const [state, setState] = useState<State>('open');
  const [search, setSearch] = useState('');
  const [below, setBelow] = useState<Choice>();
  const [owner, setOwner] = useState<Choice>();
  const query = { state, search: useCalm(search).trim() || undefined, below: below?.id, owner: owner?.id, limit: 20 };
  const key = JSON.stringify(query);
  const pages = usePages(key);
  const list = useLoad(`${key}${pages.cursor}`, (signal) => core.GET('/ledger/suspense', { params: { query: { ...query, cursor: pages.cursor } }, signal }));
  const { data } = list;
  return (
    <>
      <Note>Money that nobody can match yet waits here, with somebody who looks after it and a last day. A year ends only when nothing of it waits.</Note>
      {data && <Figures items={[
        { name: 'Not matched yet', value: amount(String(data.open)), note: data.late ? `${amount(String(data.late))} past the last day` : 'None past the last day' },
        { name: 'The oldest waits', value: data.open ? some(data.oldest, 'day') : 'None' },
        ...data.sums.map((s) => ({ name: `Came in, ${s.currency}`, value: amount(s.in), note: `Went out ${amount(s.out)}` })),
      ]} />}
      {makes(add) && !fresh && <div className="row"><Button look="main" onClick={() => setFresh(true)}>Add an amount</Button></div>}
      {fresh && <Loaded from={chart}>{({ items }) => <Add accounts={items} cancel={() => setFresh(false)} done={() => { setFresh(false); list.again(); }} />}</Loaded>}
      <Tools>
        <SearchBox label="Reference, amount or what is known" value={search} onChange={setSearch} />
        <FindField hideLabel label="Office" placeholder="All offices" value={below} onChange={setBelow} find={findOffices} />
        <FindField hideLabel label="Who looks after it" placeholder="Everybody" value={owner} onChange={setOwner} find={findStaff} />
        <SelectField hideLabel label="State" value={state} onChange={(e) => setState(e.target.value as State)} options={(Object.keys(states) as State[]).map((value) => ({ value, name: states[value] }))} />
      </Tools>
      <Table label="Suspense items" rows={data?.items} rowKey={(i) => i.id} problem={list.problem?.text} empty={state === 'solved' ? 'Nothing was matched yet.' : 'Nothing waits here.'} columns={[
        { name: 'What is known', cell: (i) => <Link href={`/accounting/suspense/${i.id}`}>{i.known}</Link> },
        { name: 'Amount', right: true, cell: money },
        { name: 'Direction', cell: (i) => directions[i.direction] },
        { name: 'Office', cell: (i) => i.office.name },
        { name: 'Since', cell: (i) => `${fullDay(i.received_on)}, ${some(i.days, 'day')}` },
        { name: 'Looks after it', cell: (i) => i.owner.name },
        { name: 'Last day', cell: (i) => fullDay(i.due_on) },
        { name: 'State', cell: (i) => <StateOf of={i} /> },
      ]} />
      {data && (
        <div className="pager">
          <span>{state === 'solved' ? 'The newest first' : 'The earliest last day first'}</span>
          <div className="row">
            <Button disabled={!pages.previous} onClick={pages.previous}>Previous</Button>
            <Button disabled={!data.next} onClick={pages.next(data.next)}>Next</Button>
          </div>
        </div>
      )}
    </>
  );
}

function Add({ accounts, done, cancel }: { accounts: Account[]; done: () => void; cancel: () => void }) {
  const { f, set } = useForm({
    office: undefined as Choice | undefined, owner: undefined as Choice | undefined, currency: '', direction: 'in' as Schemas['SuspenseDirection'], amount: '', account_id: '', received_on: '', reference: '', known: '', due_on: '',
  }, add);
  const currencies = useCurrencies();
  const currency = f.currency || currencies.items[0]?.code || '';
  const saving = useSaving();
  const { at } = saving;
  return (
    <Form right={add} title="Money that nobody can match yet" saving={saving} fields={['office_id', 'owner_id', 'currency', 'direction', 'amount', 'account_id', 'received_on', 'reference', 'known', 'due_on']} onCancel={cancel} onSave={async () => {
      const { office, owner, ...rest } = f;
      const missing = !office ? 'office_id' : !f.amount ? 'amount' : !f.account_id ? 'account_id' : !f.received_on ? 'received_on' : !owner ? 'owner_id' : !f.due_on ? 'due_on' : undefined;
      if (missing) return saving.miss(missing);
      const body = { ...rest, office_id: office!.id, owner_id: owner!.id, currency, amount: typed(f.amount), reference: f.reference.trim() || undefined };
      if (await saving.save(body, (header) => core.POST('/ledger/suspense', { params: { header }, body }))) done();
    }}>
      <Fields>
        <SelectField label="Direction" value={f.direction} onChange={(e) => set('direction', e.target.value as Item['direction'])} problem={at('direction')} options={Object.entries(directions).map(([value, name]) => ({ value, name }))} />
        <FindField label="Office" required value={f.office} onChange={(c) => set('office', c)} find={findOffices} problem={at('office_id')} />
        <CurrencyField of={currencies} value={currency} onChange={(c) => set('currency', c)} problem={at('currency')} />
        <TextField label="Amount" required inputMode="decimal" autoComplete="off" value={f.amount} onChange={(e) => set('amount', e.target.value)} problem={at('amount')} />
        <AccountField label={f.direction === 'in' ? 'Where the money lies' : 'Where the money went from'} required accounts={accounts.filter(takes(f.direction === 'in' ? 'debit' : 'credit'))} value={f.account_id} onChange={(id) => set('account_id', id ?? '')} problem={at('account_id')} />
        <TextField label={f.direction === 'in' ? 'Came on' : 'Went on'} type="date" required value={f.received_on} onChange={(e) => set('received_on', e.target.value)} problem={at('received_on')} />
        <TextField label="Reference number" maxLength={60} value={f.reference} onChange={(e) => set('reference', e.target.value)} problem={at('reference')} />
        <FindField label="Who looks after it" required value={f.owner} onChange={(c) => set('owner', c)} find={findStaff} problem={at('owner_id')} hint="From this office or one above it" />
        <TextField label="Last day" type="date" required value={f.due_on} onChange={(e) => set('due_on', e.target.value)} problem={at('due_on')} />
        <TextField label="What is known" wide required maxLength={300} value={f.known} onChange={(e) => set('known', e.target.value)} problem={at('known')} />
      </Fields>
    </Form>
  );
}

/** What branches owe each other. Over all it is zero, or the books are wrong. */
function Between() {
  const currencies = useCurrencies();
  const [office, setOffice] = useState<Choice>();
  const [chosen, setCurrency] = useState('');
  const currency = chosen || currencies.items[0]?.code || '';
  const got = useLoad<Schemas['LedgerBetweenList']>(`between ${office?.id} ${currency}`, async (signal) => (currency ? core.GET('/ledger/between-offices', { params: { query: { below: office?.id, currency } }, signal }) : {}));
  return (
    <>
      <Card><Fields>
        <FindField label="Office" placeholder="All offices of your role" value={office} onChange={setOffice} find={findOffices} hint="With all offices below it" />
        <CurrencyField of={currencies} value={currency} onChange={setCurrency} />
      </Fields></Card>
      <Loaded from={got}>{({ items, total, opening }) => (
        <>
          {office ? <Note>One part of the offices can get or owe money. Only over all offices together it must be zero.</Note>
            : isNothing(total.net) ? <Note tone="good">Over all offices together it is zero, as it must be.</Note>
              : opening && !isNothing(opening) ? <Note tone="wait">The difference of {currency} {amount(opening)} comes from opening balances. It goes away when the opening balances of all offices are booked.</Note>
                : <Note tone="bad">Over all offices together it must be zero. The day end stops until the difference is found.</Note>}
          <Table label="Money between branches" rows={items.filter((r) => ![r.gets, r.owes].every(isNothing))} rowKey={(r) => r.office?.id ?? ''} empty="No office gets money from another one." columns={[
            { name: 'Office', cell: (r) => <OfficeOf of={r} asked={{ setOffice }} /> },
            { name: 'Gets from others', right: true, cell: (r) => amount(r.gets) },
            { name: 'Owes to others', right: true, cell: (r) => amount(r.owes) },
            { name: 'Net', right: true, cell: (r) => amount(r.net) },
          ]} total={['Total', ...[total.gets, total.owes, total.net].map(amount)]} />
        </>
      )}</Loaded>
    </>
  );
}
