'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, Fields, Figures, Note, PageHead, SelectField, Table, Tabs, TextField, Tools } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { sum } from '@binas/staff-web/accounts/words';
import { amount } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { corrected } from '@binas/staff-web/correcting';
import { useForm, useLoad, usePages, useSaving } from '@binas/staff-web/data';
import { useCurrencies } from '@binas/staff-web/ledger';
import { useRights } from '@binas/staff-web/me';
import { newId } from '@binas/staff-web/new-id';
import { Form, fullDay, Loaded, NewestFirst } from '@binas/staff-web/parts';
import { usePaymentTypes } from './ending';

const count = (n: number) => n.toLocaleString('en');
const pay = 'accounts.handover.make', set = 'accounts.handover_rule.save';

/** Money that nobody came for: how much there is, what goes to the authority, and what went. */
export function UnclaimedPage() {
  const currencies = useCurrencies();
  const [chosen, setChosen] = useState<string | undefined>(() => corrected(pay)?.content.currency as string | undefined);
  const [open, setOpen] = useState(() => (corrected(set) ? 2 : 0));
  const currency = chosen ?? currencies.items[0]?.code;
  return (
    <>
      <PageHead title="Unclaimed money" crumb="Savings" />
      {currency && (
        <>
          {currencies.items.length > 1 && <Tools><SelectField hideLabel label="Currency" value={currency} onChange={(e) => setChosen(e.target.value)} options={currencies.items.map((c) => ({ value: c.code, name: `${c.code} ${c.name}` }))} /></Tools>}
          <Tabs label="Unclaimed money" open={open} onOpen={setOpen} items={[
            { name: 'For the authority', content: <Next key={currency} currency={currency} /> },
            { name: 'Paid', content: <Paid /> },
            { name: 'Rule', content: <Rule /> },
          ]} />
        </>
      )}
    </>
  );
}

const columns = [
  { name: 'Account', cell: ({ account: a }: Schemas['UnclaimedAccount']) => <Link href={`/back-office/savings/${a.id}`} className="num">{a.number}</Link> },
  { name: 'Client', cell: ({ account: a }: Schemas['UnclaimedAccount']) => a.client.name },
  { name: 'Office', cell: ({ account: a }: Schemas['UnclaimedAccount']) => a.office.name },
  { name: 'Not used since', cell: ({ account: a }: Schemas['UnclaimedAccount']) => fullDay(a.used_on) },
];
const money = { name: 'Amount', right: true, cell: (x: Schemas['UnclaimedAccount']) => amount(x.unclaimed) };

function Next({ currency }: { currency: string }) {
  const { makes } = useRights();
  const [published, setPublished] = useState<string | undefined>(() => corrected(pay)?.content.published_on as string | undefined);
  const pages = usePages(`${currency}${published}`);
  const query = { currency, published_on: published || undefined, cursor: pages.cursor, limit: 25 };
  const now = useLoad(`unclaimed ${JSON.stringify(query)}`, (signal) => core.GET('/unclaimed-money', { params: { query }, signal }));
  const rule = useLoad('unclaimed rule', (signal) => core.GET('/unclaimed-money/rule', { signal }));
  return (
    <Loaded from={now}>{(x) => (
      <>
        <Figures items={[
          { name: 'Dormant accounts', value: count(x.dormant), note: 'The clients were told' },
          { name: 'Unclaimed accounts', value: count(x.unclaimed), note: sum(currency, x.unclaimed_amount) },
          { name: `For ${rule.data?.authority ?? 'the authority'}`, value: count(x.ready), note: sum(currency, x.ready_amount) },
        ]} />
        {rule.data && <Note>Accounts that nobody used for {rule.data.years} years. First publish a notice with this list, wait {rule.data.days} days, and then pay. Until then every client can still come with an ID.</Note>}
        <Fields><TextField label="Notice published on" type="date" max={x.today} value={published ?? x.published_on} onChange={(e) => setPublished(e.target.value)} hint={`Accounts that were old enough on this day. Paid from ${fullDay(x.may_from)} on`} /></Fields>
        <Table label="Accounts for the authority" rows={x.items} rowKey={(i) => i.account.id} empty="No account is old enough." columns={[...columns, money]} />
        {(pages.previous || x.next) && <NewestFirst pages={pages} next={x.next} order="The oldest first" />}
        {x.ready > 0 && makes(pay) && (x.may_from <= x.today ? <Pay key={`${x.published_on}${x.ready}${x.ready_amount}`} of={x} done={now.again} /> : <Note tone="wait">The payment is possible from {fullDay(x.may_from)} on.</Note>)}
      </>
    )}</Loaded>
  );
}

function Pay({ of, done }: { of: Schemas['UnclaimedMoney']; done: () => void }) {
  const [id] = useState(newId);
  const { f, set: put } = useForm({ payment_type_id: '', reference: '' }, pay);
  const { options } = usePaymentTypes();
  const saving = useSaving(pay);
  return (
    <Form title={`Pay ${sum(of.currency, of.ready_amount)} to the authority`} right={pay} saving={saving} fields={['payment_type_id', 'reference']} onSave={async () => {
      const body = { currency: of.currency, published_on: of.published_on, payment_type_id: f.payment_type_id, reference: f.reference.trim(), accounts: of.ready, amount: of.ready_amount };
      if (!body.payment_type_id) return saving.miss('payment_type_id');
      if (await saving.save({ id, ...body }, (header) => core.PUT('/handovers/{id}', { params: { path: { id }, header }, body }))) done();
    }}>
      <Note tone="wait">{of.ready === 1 ? 'One account is closed with it.' : `${count(of.ready)} accounts are closed with it.`} This cannot be taken back.{of.ready === 1000 && ' One payment takes 1,000 accounts. Make another one for the rest.'}</Note>
      <Fields>
        <SelectField label="How it is paid" required value={f.payment_type_id} onChange={(e) => put('payment_type_id', e.target.value)} options={options} problem={saving.at('payment_type_id')} />
        <TextField label="Number of the payment or letter" required maxLength={100} value={f.reference} onChange={(e) => put('reference', e.target.value)} problem={saving.at('reference')} />
      </Fields>
    </Form>
  );
}

function Paid() {
  const pages = usePages('handovers');
  const [one, setOne] = useState<Schemas['Handover']>();
  const list = useLoad(`handovers ${pages.cursor}`, (signal) => core.GET('/handovers', { params: { query: { cursor: pages.cursor, limit: 25 } }, signal }));
  if (one) return <Accounts of={one} close={() => setOne(undefined)} />;
  return (
    <>
      <Table label="Payments to the authority" rows={list.data?.items} rowKey={(h) => h.id} problem={list.problem?.text} empty="Nothing was paid yet." columns={[
        { name: 'Paid on', cell: (h) => fullDay(h.on) }, { name: 'To', cell: (h) => h.authority }, { name: 'Number', cell: (h) => h.reference }, { name: 'Notice', cell: (h) => fullDay(h.published_on) },
        { name: 'Accounts', right: true, cell: (h) => <button type="button" className="text-button" aria-label={`${h.accounts} accounts of ${h.reference}`} onClick={() => setOne(h)}>{count(h.accounts)}</button> }, { name: 'Amount', right: true, cell: (h) => sum(h.currency, h.amount) },
      ]} />
      {(pages.previous || list.data?.next) && <NewestFirst pages={pages} next={list.data?.next} />}
    </>
  );
}

function Accounts({ of, close }: { of: Schemas['Handover']; close: () => void }) {
  const pages = usePages(of.id);
  const query = { currency: of.currency, handover: of.id, cursor: pages.cursor, limit: 25 };
  const list = useLoad(JSON.stringify(query), (signal) => core.GET('/unclaimed-money', { params: { query }, signal }));
  return (
    <>
      <Note>{sum(of.currency, of.amount)} paid to {of.authority} on {fullDay(of.on)}, {of.reference}.</Note>
      <Table label="Accounts of this payment" rows={list.data?.items} rowKey={(i) => i.account.id} problem={list.problem?.text} empty="There are none." columns={columns} />
      {(pages.previous || list.data?.next) && <NewestFirst pages={pages} next={list.data?.next} order="The oldest first" />}
      <div className="row"><Button onClick={close}>Back to the payments</Button></div>
    </>
  );
}

function Rule() {
  const rule = useLoad('unclaimed rule', (signal) => core.GET('/unclaimed-money/rule', { signal }));
  return <Loaded from={rule}>{(r) => <RuleForm key={r.version} of={r} done={rule.again} />}</Loaded>;
}

function RuleForm({ of, done }: { of: Schemas['UnclaimedRule']; done: () => void }) {
  const { f, set: put } = useForm({ authority: of.authority, years: String(of.years), days: String(of.days) }, set);
  const saving = useSaving(set);
  const whole = (text: unknown) => (/^\d+$/.test(String(text)) ? Number(text) : undefined);
  return (
    <Form title="When money goes to the authority" right={set} saving={saving} fields={['authority', 'years', 'days']} onSave={async () => {
      const years = whole(f.years), days = whole(f.days);
      if (years === undefined || days === undefined) return saving.miss(years === undefined ? 'years' : 'days');
      const body = { version: of.version, authority: f.authority.trim(), years, days };
      if (await saving.save(body, (header) => core.PUT('/unclaimed-money/rule', { params: { header }, body }))) done();
    }}>
      {of.version === 0 && <Note tone="wait">These are samples. The compliance office confirms what the law says.</Note>}
      <Fields>
        <TextField label="Who gets the money" required maxLength={100} value={f.authority} onChange={(e) => put('authority', e.target.value)} problem={saving.at('authority')} />
        <TextField label="Years without use" required inputMode="numeric" value={String(f.years)} onChange={(e) => put('years', e.target.value)} problem={saving.at('years')} />
        <TextField label="Days after the notice" required inputMode="numeric" value={String(f.days)} onChange={(e) => put('days', e.target.value)} problem={saving.at('days')} />
      </Fields>
      <p className="soft">When an account sleeps, and when its money is moved away, is set in each savings product.</p>
    </Form>
  );
}
