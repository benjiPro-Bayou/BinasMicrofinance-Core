'use client';

import { useState } from 'react';
import { CheckField, Fields, FindField, Note, SelectField, Table, TextField, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount, isNothing, typed } from '@binas/staff-web/amounts';
import { accountOf, findAccounts, type AccountChoice } from '@binas/staff-web/accounts/find';
import { ends, isOver, signersOf, stopWhats, sum, units, type Full } from '@binas/staff-web/accounts/words';
import { clientsOf, findClients } from '@binas/staff-web/clients/find';
import { core } from '@binas/staff-web/core';
import { corrected } from '@binas/staff-web/correcting';
import { findStaff, useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { LimitsNow } from '@binas/staff-web/limits/answer';
import { useRights } from '@binas/staff-web/me';
import { newId } from '@binas/staff-web/new-id';
import { Form, fullDay, Loaded } from '@binas/staff-web/parts';
import type { Action } from '../clients/actions';
import type { Known } from './account';
import { usePaymentTypes } from './ending';
import { PeopleFields, useSigned, type Group } from '@binas/staff-web/accounts/people';

/** What can be done with this account in the state in which it is. */
export function useAccountActions(known: Known): Action[] {
  const { makes } = useRights();
  const { a } = known;
  const { account: h, term, rules } = a;
  const { status } = h;
  if (isOver(status)) return [];
  const pending = status === 'pending';
  const used = status === 'active' || status === 'dormant';
  const active = status === 'active';
  const runs = term?.status === 'open' || term?.status === 'waits';
  const takes = active && !runs;
  const several = signersOf(a).length > 1 && (a.signing !== 'any' || a.all_above !== undefined);
  const all: (Action | false)[] = [
    (pending || used) && !(term && !term.every && !pending) && ['accounts.deposit.make', 'Deposit', <Deposit key="in" {...known} />],
    takes && ['accounts.withdrawal.make', 'Withdraw', <Withdraw key="out" {...known} />],
    takes && ['accounts.transfer.make', 'Transfer', <Transfer key="transfer" {...known} />],
    active && !term && rules.withdraw === 'notice' && ['accounts.notice.change', 'Notice of the client', <GiveNotice key="notice" {...known} />],
    takes && several && ['accounts.payment_order.change', 'Collect signatures', <WriteOrder key="order" {...known} />],
    active && !runs && rules.withdraw !== 'notice' && ['accounts.instruction.change', 'Standing instruction', <NewStanding key="standing" {...known} />],
    !pending && ['accounts.block.change', 'Block or hold', <Block key="block" {...known} />],
    !pending && ['accounts.order.change', 'Order of a court', <Block key="court" {...known} order />],
    used && rules.charges.length > 0 && ['accounts.charge.change', 'Ask a charge', <AddCharge key="charge" {...known} />],
    term !== undefined && !term.every && (pending || term.status === 'open') && ['accounts.term.save', 'At the end of the term', <AtEnd key="end" {...known} />],
    ['accounts.people.save', 'Owners and signing', <People key="people" {...known} />],
    rules.overdraft_most !== undefined && ['accounts.overdraft.save', 'Below zero', <Overdraft key="overdraft" {...known} />],
    ['accounts.staff.assign', 'Who looks after', <Assign key="staff" {...known} />],
    pending && ['accounts.status.change', 'Withdraw the account', <Status key="withdraw" {...known} what="withdraw" />, 'withdraw'],
    status === 'dormant' && ['accounts.status.change', 'Wake up', <Status key="wake" {...known} what="wake" />, 'wake'],
    status === 'unclaimed' && ['accounts.status.change', 'Give back the money', <Status key="claim" {...known} what="claim" />, 'claim'],
    used && ['accounts.status.change', runs ? 'End early' : 'Close', <Close key="close" {...known} />, 'close'],
  ];
  return all.filter((x): x is Action => x !== false && makes(x[0]));
}

const maybe = (text: string) => text.trim() || undefined;

function Deposit({ a, done }: Known) {
  const right = 'accounts.deposit.make';
  const { id, currency, status } = a.account;
  const next = a.term && (a.term.parts.find((p) => !p.paid_on)?.amount ?? a.term.amount);
  const { f, set } = useForm({ amount: next ?? '', payment_type_id: '', value_on: '', reference: '', note: '' }, right);
  const { options } = usePaymentTypes();
  const saving = useSaving();
  const { at } = saving;
  return (
    <Form title="Pay money in" right={right} saving={saving} fields={['amount', 'payment_type_id', 'value_on', 'reference', 'note']} onSave={async () => {
      const body = { amount: typed(f.amount), payment_type_id: f.payment_type_id, value_on: f.value_on || undefined, reference: maybe(f.reference), note: maybe(f.note) };
      if (await saving.save({ id, in: body }, (header) => core.POST('/accounts/{id}/deposits', { params: { path: { id }, header }, body }))) done();
    }}>
      <Note>{status === 'pending' ? 'This is the first deposit, so the account begins with it. ' : ''}Cash is taken by a teller at the counter.</Note>
      <Fields>
        <TextField label={`Amount in ${currency}`} required inputMode="decimal" autoComplete="off" value={f.amount} onChange={(e) => set('amount', e.target.value)} problem={at('amount')} />
        <SelectField label="How the money came" required value={f.payment_type_id} onChange={(e) => set('payment_type_id', e.target.value)} problem={at('payment_type_id')} options={options} />
        <TextField label="Counts for interest from" type="date" value={f.value_on} onChange={(e) => set('value_on', e.target.value)} problem={at('value_on')} hint="Empty: today. Not more than 31 days ago" />
        <TextField label="Reference" maxLength={60} value={f.reference} onChange={(e) => set('reference', e.target.value)} problem={at('reference')} hint="Such as the number of the bank slip" />
        <TextField label="Note" maxLength={300} value={f.note} onChange={(e) => set('note', e.target.value)} problem={at('note')} />
      </Fields>
    </Form>
  );
}

/** Payments whose signatures are complete. The amount and the target follow from the chosen one. */
function OrderField({ a, kind, value, onChange, problem }: { a: Full; kind: Schemas['PaymentOrder']['kind']; value: string; onChange: (order?: Schemas['PaymentOrder']) => void; problem?: string }) {
  const ready = a.payment_orders.filter((o) => o.kind === kind && o.status === 'ready');
  if (!ready.length) return null;
  return <SelectField label="Payment with its signatures" value={value} onChange={(e) => onChange(ready.find((o) => o.id === e.target.value))} problem={problem} options={[{ value: '', name: 'None of them' }, ...ready.map((o) => ({ value: o.id, name: `${amount(o.amount)}${o.to ? ` to ${o.to.number}` : ''}, ${fullDay(o.written_on)}` }))]} />;
}

const Free = ({ a }: { a: Full }) => <Note>{sum(a.account.currency, a.account.available)} can be taken out now{isNothing(a.held) ? '' : `, ${amount(a.held)} is held`}.</Note>;

function Withdraw({ a, done }: Known) {
  const right = 'accounts.withdrawal.make';
  const { id, currency } = a.account;
  const { f, set, setForm } = useForm({ amount: '', payment_type_id: '', order_id: '', reference: '', note: '' }, right);
  const { options } = usePaymentTypes();
  const saving = useSaving();
  const { at } = saving;
  const signed = useSigned(a, f.amount);
  return (
    <Form title="Take money out" right={right} saving={saving} wrong={!f.order_id && signed.missing} fields={['amount', 'payment_type_id', 'order_id', 'reference', 'note']} onSave={async () => {
      const body = { amount: typed(f.amount), payment_type_id: f.payment_type_id, order_id: f.order_id || undefined, signed_by: f.order_id ? undefined : signed.signed_by, reference: maybe(f.reference), note: maybe(f.note) };
      if (await saving.save({ id, out: body }, (header) => core.POST('/accounts/{id}/withdrawals', { params: { path: { id }, header }, body }))) done();
    }}>
      <Free a={a} />
      <Fields>
        <OrderField a={a} kind="withdrawal" value={f.order_id} problem={at('order_id')} onChange={(o) => setForm({ ...f, order_id: o?.id ?? '', amount: o?.amount ?? f.amount })} />
        <TextField label={`Amount in ${currency}`} required readOnly={!!f.order_id} inputMode="decimal" autoComplete="off" value={f.amount} onChange={(e) => set('amount', e.target.value)} problem={at('amount')} />
        <SelectField label="How the money goes" required value={f.payment_type_id} onChange={(e) => set('payment_type_id', e.target.value)} problem={at('payment_type_id')} options={options} hint="Cash is paid by a teller at the counter" />
        <TextField label="Reference" maxLength={60} value={f.reference} onChange={(e) => set('reference', e.target.value)} problem={at('reference')} />
        <TextField label="Note" maxLength={300} value={f.note} onChange={(e) => set('note', e.target.value)} problem={at('note')} />
      </Fields>
      <LimitsNow client={a.account.client.id} account={id} sum={f.amount} />
      {!f.order_id && signed.field}
    </Form>
  );
}

/** What was chosen by name in a request that was sent back is looked up first. */
function useChosen(right: string, field: string) {
  const id = corrected(right)?.content[field] as string | undefined;
  return useLoad(`chosen ${id}`, async () => ({ data: { account: await accountOf(id) } }));
}

export function Transfer(known: Known) {
  const first = useChosen('accounts.transfer.make', 'to_id');
  return <Loaded from={first}>{({ account }) => <SendMoney {...known} first={account} />}</Loaded>;
}
function SendMoney({ a, done, first }: Known & { first?: AccountChoice }) {
  const right = 'accounts.transfer.make';
  const { id, currency, client } = a.account;
  const [to, setTo] = useState(first);
  const { f, set, setForm } = useForm({ amount: '', order_id: '', reference: '', note: '' }, right);
  const saving = useSaving();
  const { at } = saving;
  const signed = useSigned(a, f.amount);
  return (
    <Form title="Move money to another account" right={right} saving={saving} wrong={!f.order_id && signed.missing} fields={['to_id', 'amount', 'order_id', 'reference', 'note']} onSave={async () => {
      if (!to) { saving.miss('to_id'); return; }
      const body = { to_id: to.id, amount: typed(f.amount), order_id: f.order_id || undefined, signed_by: f.order_id ? undefined : signed.signed_by, reference: maybe(f.reference), note: maybe(f.note) };
      if (await saving.save({ id, transfer: body }, (header) => core.POST('/accounts/{id}/transfers', { params: { path: { id }, header }, body }))) done();
    }}>
      <Free a={a} />
      <Fields>
        <OrderField a={a} kind="transfer" value={f.order_id} problem={at('order_id')} onChange={(o) => { setForm({ ...f, order_id: o?.id ?? '', amount: o?.amount ?? f.amount }); if (o?.to) setTo({ id: o.to.id, name: `${o.to.number}, ${o.to.name}` }); }} />
        <FindField label="To account" required value={to} onChange={setTo} find={findAccounts({ currency, not: id })} problem={at('to_id')} placeholder="Account number or name" hint={to?.note ?? 'Of this client or of somebody else'} />
        <TextField label={`Amount in ${currency}`} required readOnly={!!f.order_id} inputMode="decimal" autoComplete="off" value={f.amount} onChange={(e) => set('amount', e.target.value)} problem={at('amount')} />
        <TextField label="Reference" maxLength={60} value={f.reference} onChange={(e) => set('reference', e.target.value)} problem={at('reference')} />
        <TextField label="Note" maxLength={300} value={f.note} onChange={(e) => set('note', e.target.value)} problem={at('note')} />
      </Fields>
      {to && to.client !== client.id && <LimitsNow client={client.id} account={id} sum={f.amount} />}
      {!f.order_id && signed.field}
    </Form>
  );
}

function GiveNotice({ a, done }: Known) {
  const right = 'accounts.notice.change';
  const { id, currency } = a.account;
  const { f, set } = useForm({ amount: '' }, right);
  const [item] = useState(newId);
  const saving = useSaving();
  return (
    <Form title="The client wants money later" right={right} saving={saving} fields={['amount']} onSave={async () => {
      const body = { amount: typed(f.amount) };
      if (await saving.save({ item, ...body }, (header) => core.PUT('/accounts/{id}/notices/{item}', { params: { path: { id, item }, header }, body }))) done();
    }}>
      <Note>The money is free after the days of notice of this product.</Note>
      <Fields><TextField label={`Amount in ${currency}`} required inputMode="decimal" autoComplete="off" value={f.amount} onChange={(e) => set('amount', e.target.value)} problem={saving.at('amount')} /></Fields>
    </Form>
  );
}

function WriteOrder(known: Known) {
  const first = useChosen('accounts.payment_order.change', 'to_id');
  return <Loaded from={first}>{({ account }) => <OrderForm {...known} first={account} />}</Loaded>;
}
function OrderForm({ a, done, first }: Known & { first?: Choice }) {
  const right = 'accounts.payment_order.change';
  const { id, currency } = a.account;
  const [to, setTo] = useState(first);
  const { f, set } = useForm({ kind: 'withdrawal' as Schemas['PaymentOrder']['kind'], amount: '', until_on: '', note: '', signed_by: [] as string[] }, right);
  const [item] = useState(newId);
  const saving = useSaving();
  const { at } = saving;
  return (
    <Form title="A payment that waits for signatures" right={right} saving={saving} fields={['to_id', 'amount', 'until_on', 'note']} onSave={async () => {
      if (f.kind === 'transfer' && !to) { saving.miss('to_id'); return; }
      const body = { kind: f.kind, amount: typed(f.amount), to_id: f.kind === 'transfer' ? to?.id : undefined, until_on: f.until_on || undefined, note: maybe(f.note), signed_by: f.signed_by };
      if (await saving.save({ item, ...body }, (header) => core.PUT('/accounts/{id}/payment-orders/{item}', { params: { path: { id, item }, header }, body }))) done();
    }}>
      <Note>Nothing is paid yet. When enough people signed, it is chosen under Withdraw or Transfer.</Note>
      <Fields>
        <SelectField label="Payment" value={f.kind} onChange={(e) => set('kind', e.target.value as typeof f.kind)} options={[{ value: 'withdrawal', name: 'Withdrawal' }, { value: 'transfer', name: 'Transfer' }]} />
        {f.kind === 'transfer' && <FindField label="To account" required value={to} onChange={setTo} find={findAccounts({ currency, not: id })} problem={at('to_id')} placeholder="Account number or name" />}
        <TextField label={`Amount in ${currency}`} required inputMode="decimal" autoComplete="off" value={f.amount} onChange={(e) => set('amount', e.target.value)} problem={at('amount')} />
        <TextField label="Counts until" type="date" value={f.until_on} onChange={(e) => set('until_on', e.target.value)} problem={at('until_on')} hint="Empty: no end" />
        <TextField label="Note" maxLength={300} value={f.note} onChange={(e) => set('note', e.target.value)} problem={at('note')} />
      </Fields>
      <fieldset className="choose">
        <legend>Who signed already</legend>
        {signersOf(a).map((c) => <CheckField key={c.id} label={c.name} checked={f.signed_by.includes(c.id)} onChange={(e) => set('signed_by', e.target.checked ? [...f.signed_by, c.id] : f.signed_by.filter((x) => x !== c.id))} />)}
      </fieldset>
    </Form>
  );
}

export function NewStanding(known: Known) {
  const first = useChosen('accounts.instruction.change', 'to_id');
  return <Loaded from={first}>{({ account }) => <StandingForm {...known} first={account} />}</Loaded>;
}
function StandingForm({ a, done, first }: Known & { first?: Choice }) {
  const right = 'accounts.instruction.change';
  const { id, currency } = a.account;
  const [to, setTo] = useState(first);
  const { f, set } = useForm({ name: '', amount: '', every: 1, unit: 'months' as Schemas['AccountUnit'], first_on: '', until_on: '', tries: 3 }, right);
  const [item] = useState(newId);
  const saving = useSaving();
  const { at } = saving;
  const signed = useSigned(a, f.amount);
  return (
    <Form title="Move money again and again" right={right} saving={saving} wrong={signed.missing} fields={['name', 'to_id', 'amount', 'every', 'unit', 'first_on', 'until_on', 'tries']} onSave={async () => {
      if (!to) { saving.miss('to_id'); return; }
      const body = { name: f.name, to_id: to.id, amount: typed(f.amount), every: f.every, unit: f.unit, first_on: f.first_on, until_on: f.until_on || undefined, tries: f.tries, signed_by: signed.signed_by };
      if (await saving.save({ item, ...body }, (header) => core.PUT('/accounts/{id}/instructions/{item}', { params: { path: { id, item }, header }, body }))) done();
    }}>
      <Fields>
        <TextField label="Name" required maxLength={60} value={f.name} onChange={(e) => set('name', e.target.value)} problem={at('name')} hint="For example: rent" />
        <FindField label="To account" required value={to} onChange={setTo} find={findAccounts({ currency, not: id })} problem={at('to_id')} placeholder="Account number or name" />
        <TextField label={`Amount in ${currency}`} required inputMode="decimal" autoComplete="off" value={f.amount} onChange={(e) => set('amount', e.target.value)} problem={at('amount')} />
        <TextField label="Repeats every" required type="number" min={0} max={366} value={String(f.every)} onChange={(e) => set('every', Number(e.target.value))} problem={at('every')} hint="0: only once" />
        <SelectField label="Days, weeks or months" value={f.unit} onChange={(e) => set('unit', e.target.value as typeof f.unit)} problem={at('unit')} options={Object.entries(units).map(([value, name]) => ({ value, name }))} />
        <TextField label="The first time on" required type="date" value={f.first_on} onChange={(e) => set('first_on', e.target.value)} problem={at('first_on')} />
        <TextField label="Until" type="date" value={f.until_on} onChange={(e) => set('until_on', e.target.value)} problem={at('until_on')} hint="Empty: no end" />
        <TextField label="With too little money, try again for" required type="number" min={0} max={30} value={String(f.tries)} onChange={(e) => set('tries', Number(e.target.value))} problem={at('tries')} hint="Days. The client gets a message" />
      </Fields>
      {signed.field}
      <Note>It is paid at the day end, once for each day on which it is due.</Note>
    </Form>
  );
}

function Block({ a, done, order }: Known & { order?: boolean }) {
  const right = order ? 'accounts.order.change' : 'accounts.block.change';
  const { id, currency } = a.account;
  const { f, set } = useForm({ what: 'debit' as Schemas['StopWhat'], amount: '', reason: '', until_on: '' }, right);
  const [item] = useState(newId);
  const saving = useSaving();
  const { at } = saving;
  return (
    <Form title={order ? 'Order of a court or an authority' : 'Block the account or hold money'} right={right} saving={saving} fields={['what', 'amount', 'reason', 'until_on']} onSave={async () => {
      const body = { what: f.what, amount: f.what === 'amount' ? typed(f.amount) : undefined, reason: f.reason, until_on: f.until_on || undefined };
      const send = { params: { path: { id, item } }, body };
      if (await saving.save({ item, order, ...body }, (header) => (order ? core.PUT('/accounts/{id}/orders/{item}', { ...send, params: { ...send.params, header } }) : core.PUT('/accounts/{id}/blocks/{item}', { ...send, params: { ...send.params, header } })))) done();
    }}>
      <Note>{order ? 'Only the compliance office can end it again.' : 'For the client or the branch. An order of a court is set by the compliance office.'}</Note>
      <Fields>
        <SelectField label="What" value={f.what} onChange={(e) => set('what', e.target.value as typeof f.what)} problem={at('what')} options={Object.entries(stopWhats).map(([value, name]) => ({ value, name: value === 'amount' ? 'Hold an amount' : name }))} />
        {f.what === 'amount' && <TextField label={`Amount in ${currency}`} required inputMode="decimal" autoComplete="off" value={f.amount} onChange={(e) => set('amount', e.target.value)} problem={at('amount')} />}
        <TextField label="Until" type="date" value={f.until_on} onChange={(e) => set('until_on', e.target.value)} problem={at('until_on')} hint="Empty: until somebody ends it" />
        <TextField label="Reason" required maxLength={300} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={at('reason')} hint={order ? 'With the number of the letter' : undefined} />
      </Fields>
    </Form>
  );
}

function AddCharge({ a, done }: Known) {
  const right = 'accounts.charge.change';
  const { id } = a.account;
  const { f, set } = useForm({ charge_id: '', amount: '', note: '' }, right);
  const [item] = useState(newId);
  const saving = useSaving();
  const { at } = saving;
  return (
    <Form title="Ask a charge" right={right} saving={saving} fields={['charge_id', 'amount', 'note']} onSave={async () => {
      const body = { charge_id: f.charge_id, amount: typed(f.amount) || undefined, note: maybe(f.note) };
      if (await saving.save({ item, ...body }, (header) => core.PUT('/accounts/{id}/charges/{item}', { params: { path: { id, item }, header }, body }))) done();
    }}>
      <Note>It is taken at once when there is enough money. Otherwise it waits for the next deposit.</Note>
      <Fields>
        <SelectField label="Charge" required value={f.charge_id} onChange={(e) => set('charge_id', e.target.value)} problem={at('charge_id')} options={[{ value: '', name: 'Choose' }, ...a.rules.charges.map((c) => ({ value: c.id, name: c.name }))]} />
        <TextField label="Percent of which amount" inputMode="decimal" autoComplete="off" value={f.amount} onChange={(e) => set('amount', e.target.value)} problem={at('amount')} hint="Only for a charge that is a percentage" />
        <TextField label="Note" maxLength={300} value={f.note} onChange={(e) => set('note', e.target.value)} problem={at('note')} />
      </Fields>
    </Form>
  );
}

/** Savings accounts of the same client that can take the money of a deposit. */
export function useOwnSavings(client: string, currency: string, not?: string) {
  const own = useLoad(`own ${client}`, (signal) => core.GET('/accounts', { params: { query: { client, kind: 'savings', limit: 50 } }, signal }));
  return [{ value: '', name: 'None' }, ...(own.data?.items ?? []).filter((x) => x.client.id === client && x.id !== not && x.currency === currency && (x.status === 'active' || x.status === 'pending')).map((x) => ({ value: x.id, name: `${x.number}, ${x.product.name}` }))];
}

function AtEnd({ a, done }: Known) {
  const right = 'accounts.term.save';
  const { id, currency, client } = a.account;
  const term = a.term!;
  const { f, set } = useForm({ on_end: term.on_end, to_id: term.to?.id ?? '', interest_to: term.interest_to?.id ?? '' }, right);
  const own = useOwnSavings(client.id, currency);
  const saving = useSaving();
  const { at } = saving;
  return (
    <Form title="At the end of the term" right={right} saving={saving} fields={['on_end', 'to_id', 'interest_to']} onSave={async () => {
      const body = { version: a.version, on_end: f.on_end, to_id: (f.on_end !== 'renew_all' && f.to_id) || undefined, interest_to: f.interest_to || undefined };
      if (await saving.save({ id, term: body }, (header) => core.PUT('/accounts/{id}/term', { params: { path: { id }, header }, body }))) done();
    }}>
      <Fields>
        <SelectField label="At the end" value={f.on_end} onChange={(e) => set('on_end', e.target.value as typeof f.on_end)} problem={at('on_end')} options={Object.entries(ends).map(([value, name]) => ({ value, name }))} />
        {f.on_end !== 'renew_all' && <SelectField label="The money goes to" value={f.to_id} onChange={(e) => set('to_id', e.target.value)} problem={at('to_id')} options={own} hint="Without one, it waits here for the client" />}
        <SelectField label="Interest before the end goes to" value={f.interest_to} onChange={(e) => set('interest_to', e.target.value)} problem={at('interest_to')} options={own} hint="None: it stays in the deposit" />
      </Fields>
    </Form>
  );
}

function People(known: Known) {
  const sent = corrected('accounts.people.save')?.content as Schemas['AccountPeopleInput'] | undefined;
  const { a } = known;
  const names = useLoad('people', async () => ({ data: sent ? { people: await clientsOf(sent.people.map((p) => p.client_id)), child: (await clientsOf(sent.client_id ? [sent.client_id] : []))[0] } : { people: [] as Choice[], child: undefined } }));
  return <Loaded from={names}>{(n) => (
    <PeopleForm {...known} child={n.child} first={sent
      ? { people: n.people.map((p) => ({ ...p, role: sent.people.find((x) => x.client_id === p.id)!.role })), signing: sent.signing, all_above: sent.all_above ?? '' }
      : { people: a.people.map((p) => ({ id: p.client.id, name: p.client.name, note: p.client.number, role: p.role })), signing: a.signing, all_above: a.all_above ?? '' }} />
  )}</Loaded>;
}
function PeopleForm({ a, done, first, child: grown }: Known & { first: Group; child?: Choice }) {
  const { id, client } = a.account;
  const [group, setGroup] = useState(first);
  const [child, setChild] = useState(grown);
  const saving = useSaving();
  return (
    <Form title="Owners and signing" right="accounts.people.save" saving={saving} fields={['people', 'people.', 'signing', 'all_above', 'client_id']} onSave={async () => {
      const body = { version: a.version, client_id: child?.id, people: group.people.map((p) => ({ client_id: p.id, role: p.role })), signing: group.signing, all_above: group.signing === 'all' ? undefined : typed(group.all_above) || undefined };
      if (await saving.save({ id, people: body }, (header) => core.PUT('/accounts/{id}/people', { params: { path: { id }, header }, body }))) done();
    }}>
      <Note>{client.name} is the first owner.</Note>
      {a.child && <Fields><FindField label={`New owner: ${a.child.name}`} value={child} onChange={setChild} find={findClients('person')} problem={saving.at('client_id')} placeholder="Name, number or phone" hint="When the child is old enough and is a client now. From then on the account is the child's own" /></Fields>}
      <PeopleFields value={group} onChange={setGroup} owners={2} signers within={saving.within('people')} at={saving.at} />
    </Form>
  );
}

function Overdraft({ a, done }: Known) {
  const right = 'accounts.overdraft.save';
  const { id, currency } = a.account;
  const { f, set } = useForm({ amount: isNothing(a.overdraft) ? '' : a.overdraft, reason: '' }, right);
  const saving = useSaving();
  return (
    <Form title="How far the account may go below zero" right={right} saving={saving} fields={['amount', 'reason']} onSave={async () => {
      const body = { version: a.version, amount: typed(f.amount) || '0', reason: maybe(f.reason) };
      if (await saving.save({ id, overdraft: body }, (header) => core.PUT('/accounts/{id}/overdraft', { params: { path: { id }, header }, body }))) done();
    }}>
      <Fields>
        <TextField label={`Amount in ${currency}`} inputMode="decimal" autoComplete="off" value={f.amount} onChange={(e) => set('amount', e.target.value)} problem={saving.at('amount')} hint={`At the most ${amount(a.rules.overdraft_most ?? '0')}. Empty: never`} />
        <TextField label="Reason" maxLength={300} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={saving.at('reason')} />
      </Fields>
    </Form>
  );
}

function Assign({ a, done }: Known) {
  const { id, staff: now } = a.account;
  const [staff, setStaff] = useState<Choice | undefined>(now);
  const saving = useSaving();
  return (
    <Form title="Who looks after" right="accounts.staff.assign" saving={saving} fields={['staff_id']} onSave={async () => {
      const body = { version: a.version, staff_id: staff?.id };
      if (await saving.save({ id, staff: body }, (header) => core.PUT('/accounts/{id}/staff', { params: { path: { id }, header }, body }))) done();
    }}>
      <Fields><FindField label="Member of staff" value={staff} onChange={setStaff} find={findStaff} problem={saving.at('staff_id')} hint={`Now: ${now?.name ?? 'nobody'}. Empty for nobody`} /></Fields>
    </Form>
  );
}

const steps = {
  withdraw: ['Withdraw the account', 'The client does not want it any more. Nothing was paid in yet.'], wake: ['Wake up the account', 'The client is here with an ID. Compare the photo and the signature first.'],
  claim: ['Give back the money', 'The client is here with an ID. The money comes back into the account, and interest begins today.'],
} as const;

/** The ID papers of the people of an account that are valid. */
function usePapers(people: string[]) {
  const all = useLoad(`papers ${people.join()}`, async (signal) => {
    const found = await Promise.all(people.map((id) => core.GET('/clients/{id}', { params: { path: { id } }, signal })));
    return { data: found.flatMap(({ data }) => (data?.papers ?? []).filter((p) => p.kind === 'identity' && p.status === 'active')
      .map((p) => ({ value: p.id, name: `${data!.client.name}: ${p.type}${p.number ? `, ${p.number}` : ''}` }))) };
  });
  return all.data;
}

function Status({ a, done, what }: Known & { what: keyof typeof steps }) {
  const right = 'accounts.status.change';
  const { id } = a.account;
  const comes = what !== 'withdraw';
  const { f, set } = useForm({ reason: '', paper_id: '', seen: false }, right);
  const papers = usePapers(comes ? [a.account.client.id, ...a.people.map((p) => p.client.id)] : []);
  const saving = useSaving();
  return (
    <Form title={steps[what][0]} right={right} saving={saving} fields={['reason', 'paper_id', 'seen']} onSave={async () => {
      if (comes && !f.paper_id) return saving.miss('paper_id');
      const body = { version: a.version, what, reason: f.reason, ...(comes ? { paper_id: f.paper_id, seen: f.seen } : {}) };
      if (await saving.save({ id, ...body }, (header) => core.PUT('/accounts/{id}/status', { params: { path: { id }, header }, body }))) done();
    }}>
      <Note>{steps[what][1]}{what === 'claim' && ` ${sum(a.account.currency, a.unclaimed)} is given back.`}</Note>
      <Fields>
        {comes && <SelectField label="ID paper that the client shows" required value={f.paper_id} onChange={(e) => set('paper_id', e.target.value)} problem={saving.at('paper_id')} hint="It is with the papers of the client. Add it there first when it is new"
          options={[{ value: '', name: papers?.length === 0 ? 'No valid ID paper is there' : 'Choose' }, ...(papers ?? [])]} />}
        <TextField label={comes ? 'Why it was not used' : 'Reason'} required maxLength={200} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={saving.at('reason')} />
      </Fields>
      {comes && <CheckField label="I compared the person with the photo and the signature" checked={f.seen} onChange={(e) => set('seen', e.target.checked)} />}
      {saving.at('seen') && <Note tone="bad">{saving.at('seen')}</Note>}
    </Form>
  );
}

/** The deposit now against waiting for its end. */
function Endings({ today, end }: { today?: Schemas['EndingFigures']; end?: Schemas['EndingFigures'] }) {
  const line = (name: string, of: (x: Schemas['EndingFigures']) => string) => ({ name, today: today && of(today), end: end && of(end) });
  const total = line('The client gets', (x) => amount(x.paid_out));
  return (
    <Table label="What the client gets" rows={[line('Balance now', (x) => amount(x.balance)), line('Interest a year', (x) => `${x.rate}%`), line('Interest still to come', (x) => amount(x.interest)), line('Tax', (x) => amount(x.tax)), line('Charges', (x) => amount(x.charges))]} rowKey={(l) => l.name}
      columns={[{ name: 'What', cell: (l) => l.name }, ...(today ? [{ name: `Today, ${fullDay(today.on)}`, right: true, cell: (l: typeof total) => l.today }] : []), ...(end ? [{ name: `At the end, ${fullDay(end.on)}`, right: true, cell: (l: typeof total) => l.end }] : [])]}
      total={[total.name, ...(today ? [total.today] : []), ...(end ? [total.end] : [])]} />
  );
}

function Close({ a, done }: Known) {
  const right = 'accounts.status.change';
  const { id, currency, client } = a.account;
  const early = a.term?.status === 'open';
  const ending = useLoad(`ending ${id}`, (signal) => core.GET('/accounts/{id}/ending', { params: { path: { id } }, signal }));
  const { f, set } = useForm({ reason: '', to_id: '', payment_type_id: '' }, right);
  const own = useOwnSavings(client.id, currency, id);
  const { options } = usePaymentTypes();
  const saving = useSaving();
  const { at } = saving;
  const signed = useSigned(a, a.account.balance);
  const nothing = ending.data && isNothing(ending.data.today.paid_out);
  return (
    <Form title={early ? 'End the deposit before its day' : 'Close the account'} right={right} saving={saving} wrong={signed.missing || ending.data?.why_not !== undefined} fields={['reason', 'to_id', 'payment_type_id']} onSave={async () => {
      const body = { version: a.version, what: 'close' as const, reason: f.reason, to_id: f.to_id || undefined, payment_type_id: f.to_id ? undefined : f.payment_type_id || undefined, signed_by: signed.signed_by };
      if (await saving.save({ id, ...body }, (header) => core.PUT('/accounts/{id}/status', { params: { path: { id }, header }, body }))) done();
    }}>
      <Loaded from={ending}>{(e) => (
        <>
          {e.why_not && <Note tone="bad">It cannot end today: {e.why_not}</Note>}
          <Endings today={e.why_not ? undefined : e.today} end={e.at_end} />
          {!e.why_not && e.today.interest.startsWith('-') && <Note tone="wait">Interest that was paid already is taken back, because the deposit ends early.</Note>}
        </>
      )}</Loaded>
      <Fields>
        {!nothing && own.length > 1 && <SelectField label="The money goes to the account" value={f.to_id} onChange={(e) => set('to_id', e.target.value)} problem={at('to_id')} options={own} />}
        {!nothing && !f.to_id && <SelectField label={own.length > 1 ? 'Or it is paid out by' : 'It is paid out by'} value={f.payment_type_id} onChange={(e) => set('payment_type_id', e.target.value)} problem={at('payment_type_id')} options={options} hint="Cash is paid by a teller at the counter" />}
        <TextField label="Reason" required maxLength={300} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={at('reason')} />
      </Fields>
      {signed.field}
    </Form>
  );
}
