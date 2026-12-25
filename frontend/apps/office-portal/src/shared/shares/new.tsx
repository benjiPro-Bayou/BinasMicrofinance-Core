'use client';

import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useState } from 'react';
import { Card, Details, Fields, FindField, Note, PageHead, SelectField, TextField, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount } from '@binas/staff-web/amounts';
import { sum, worth, type Full } from '@binas/staff-web/accounts/words';
import { clientsOf, findClients } from '@binas/staff-web/clients/find';
import { core } from '@binas/staff-web/core';
import { corrected } from '@binas/staff-web/correcting';
import { useLoad, useSaving } from '@binas/staff-web/data';
import { newId } from '@binas/staff-web/new-id';
import { Form, Loaded } from '@binas/staff-web/parts';
import { useSigned } from '@binas/staff-web/accounts/people';
import { home } from './words';

const right = 'shares.trade.make';
type Input = Schemas['ShareOpening'];
type Start = { client?: Choice; sent?: Input };

async function begin(client?: string): Promise<Start> {
  const sent = corrected(right, '/opening')?.content as Input | undefined;
  const id = sent?.client_id ?? client;
  return { sent, client: id ? (await clientsOf([id]))[0] : undefined };
}

export function NewShares({ client }: { client?: string }) {
  const start = useLoad('start', async () => ({ data: await begin(client) }));
  return (
    <>
      <PageHead title="New share account" crumb={<Link href={home}>Shares</Link>} />
      <Loaded from={start}>{(s) => <Choose start={s} />}</Loaded>
    </>
  );
}

function Choose({ start: { client: first, sent } }: { start: Start }) {
  const [client, setClient] = useState(first);
  const [product, setProduct] = useState(sent?.product_id ?? '');
  const [money, setMoney] = useState(sent?.money_account_id ?? '');
  const form = useLoad(`form ${client?.id}`, async (signal) => (client ? core.GET('/share-form', { params: { query: { client: client.id } }, signal }) : { data: undefined }));
  const p = form.data?.products.find((x) => x.id === product);
  const accounts = form.data?.accounts.filter((a) => !p || a.currency === p.currency) ?? [];
  const chosen = accounts.find((a) => a.id === money);
  const account = useLoad(`account ${chosen?.id}`, async (signal) => (chosen ? core.GET('/accounts/{id}', { params: { path: { id: chosen.id } }, signal }) : { data: undefined }));
  return (
    <>
      <Card title="Client and shares">
        <Fields>
          <FindField label="Client" required value={client} onChange={(c) => { setClient(c); setProduct(''); setMoney(''); }} find={findClients()} placeholder="Name, number or phone" />
          {form.data && form.data.products.length > 0 && <SelectField label="Shares" required value={product} onChange={(e) => setProduct(e.target.value)} options={[{ value: '', name: 'Choose' }, ...form.data.products.map((x) => ({ value: x.id, name: x.why_not.length ? `${x.name} (not possible now)` : x.name }))]} />}
          {p && accounts.length > 0 && <SelectField label="Paid from the account" required value={money} onChange={(e) => setMoney(e.target.value)} options={[{ value: '', name: 'Choose' }, ...accounts.map((a) => ({ value: a.id, name: `${a.number}, ${sum(a.currency, a.available)} free` }))]} hint="Dividends come into it too" />}
        </Fields>
        {form.problem && <Note tone="bad">{form.problem.text}</Note>}
        {form.data?.products.length === 0 && <Note>There are no shares to buy. The administration adds the product.</Note>}
        {p && p.why_not.length > 0 && <Note tone="bad">This client cannot buy them now: {p.why_not.join('; ')}.</Note>}
        {p && accounts.length === 0 && <Note tone="bad">The client needs an open savings account in {p.currency} first, because shares are paid from it.</Note>}
        {p && <Details items={[['Price of one share', sum(p.currency, p.price)], ['Can still be sold', String(p.left)], ['Cannot be given back for', p.lock_days ? `${p.lock_days} days` : 'No time'], ...(p.description ? [['About', p.description] as [string, string]] : [])]} />}
      </Card>
      {client && p && p.why_not.length === 0 && chosen && <Loaded from={account}>{(a) => <Fill key={`${p.id} ${a.account.id}`} client={client} p={p} account={a} sent={sent} />}</Loaded>}
    </>
  );
}

function Fill({ client, p, account, sent }: { client: Choice; p: Schemas['ShareChoice']; account: Full; sent?: Input }) {
  const router = useRouter();
  const [id] = useState(newId);
  const [shares, setShares] = useState(String(sent?.shares ?? p.usual));
  const total = worth(p.price, shares);
  const signed = useSigned(account, total);
  const saving = useSaving();
  return (
    <Form title="How many" right={right} saving={saving} wrong={signed.missing} fields={['shares']} onCancel={() => router.push(home)} onSave={async () => {
      const body = { client_id: client.id, product_id: p.id, money_account_id: account.account.id, shares: Number(shares) || 0, signed_by: signed.signed_by };
      if (await saving.save({ id, ...body }, (header) => core.PUT('/share-accounts/{id}/opening', { params: { path: { id }, header }, body }))) router.push(`${home}/${id}`);
    }}>
      <Fields><TextField label="Number of shares" required type="number" min={p.least ?? 1} max={p.most} value={shares} onChange={(e) => setShares(e.target.value)} problem={saving.at('shares')} hint={`${p.least ? `At the least ${p.least}` : 'One or more'}${p.most ? `, at the most ${p.most}` : ''}`} /></Fields>
      {total && <Note>Together {p.currency} {amount(total)}. The charges of the product come on top.</Note>}
      {signed.field}
    </Form>
  );
}
