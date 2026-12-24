'use client';

import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useState } from 'react';
import { Button, Card, Chip, Confirm, Details, Fields, FindField, Note, PageHead, Table, Tabs, TextField, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '../../../../core';
import { AccountForm } from '../../../../shared/account-form';
import { amount, money } from '../../../../shared/amounts';
import { findOffices, useLoad, usePages, useSaving } from '../../../../shared/data';
import { accountName, cameFrom, kinds, manuals, useChart, type Account } from '../../../../shared/ledger';
import { useRights } from '../../../../shared/me';
import { fullDay, Loaded, NewestFirst, Went } from '../../../../shared/parts';

export function AccountPage({ id }: { id: string }) {
  const { sees } = useRights();
  const chart = useChart();
  const full = useLoad(id, (signal) => core.GET('/ledger/accounts/{id}', { params: { path: { id } }, signal }));
  const again = () => { chart.again(); full.again(); };
  return (
    <Loaded from={chart}>{({ items }) => {
      const account = items.find((a) => a.id === id);
      if (!account) return <Note tone="bad">This account does not exist.</Note>;
      return (
        <>
          <PageHead title={accountName(account)} crumb={<Link href="/accounting/chart-of-accounts">Chart of accounts</Link>}>
            {full.data && !full.data.used && <Delete account={account} />}
          </PageHead>
          <Tabs label={accountName(account)} items={[
            ...(sees('ledger.entry.view') && !account.header ? [{ name: 'Entries', content: <><Loaded from={full}>{(a) => <Balances of={a} />}</Loaded><Lines id={id} /></> }] : []),
            { name: 'Account', content: <><About account={account} accounts={items} /><AccountForm key={account.version} accounts={items} account={account} done={again} /></> },
          ]} />
        </>
      );
    }}</Loaded>
  );
}

const About = ({ account: a, accounts }: { account: Account; accounts: Account[] }) => (
  <Card title="Account" right={a.status === 'active' ? <Chip tone="good">Active</Chip> : <Chip tone="off">Disabled</Chip>}>
    <Details items={[['Kind', kinds[a.kind]], ['Code', a.code], ['Use', a.header ? 'Header' : 'Detail'], ['Belongs to', accountName(accounts.find((p) => p.id === a.parent_id)) || 'None'], ['Entries by hand', manuals[a.manual]], ['Tag', a.tag ?? 'None']]} />
  </Card>
);

const Balances = ({ of: { balances } }: { of: Schemas['LedgerAccountFull'] }) => (
  <Table label="Balances" rows={balances} rowKey={(b) => b.currency} empty="Nothing was booked on this account yet." columns={[
    { name: 'Currency', cell: (b) => b.currency },
    { name: 'Debit', right: true, cell: (b) => amount(b.debit) },
    { name: 'Credit', right: true, cell: (b) => amount(b.credit) },
    { name: 'Balance', right: true, cell: (b) => <b>{amount(b.balance)}</b> },
  ]} />
);

function Lines({ id }: { id: string }) {
  const [below, setBelow] = useState<Choice>();
  const [from, setFrom] = useState('');
  const [until, setUntil] = useState('');
  const query = { below: below?.id, from: from || undefined, until: until || undefined, limit: 25 };
  const key = JSON.stringify([id, query]);
  const pages = usePages(key);
  const list = useLoad(`${key}${pages.cursor}`, (signal) => core.GET('/ledger/accounts/{id}/lines', { params: { path: { id }, query: { ...query, cursor: pages.cursor } }, signal }));
  return (
    <>
      <Fields>
        <FindField label="Office" placeholder="All offices" value={below} onChange={setBelow} find={findOffices} />
        <TextField label="From" type="date" value={from} onChange={(e) => setFrom(e.target.value)} />
        <TextField label="To" type="date" value={until} onChange={(e) => setUntil(e.target.value)} />
      </Fields>
      <Table label="Entries of this account" rows={list.data?.items} rowKey={(l) => `${l.entry_id} ${l.number}`} problem={list.problem?.text} empty="No entry fits." columns={[
        { name: 'Entry', cell: (l) => <Link href={`/accounting/entries/${l.entry_id}`}>{l.entry_number}-{l.number}</Link> },
        { name: 'Date', cell: (l) => fullDay(l.date) },
        { name: 'Office', cell: (l) => l.office.name },
        { name: 'Detail', cell: (l) => l.comment ?? cameFrom(l.source) },
        { name: 'Debit', right: true, cell: (l) => l.side === 'debit' && money(l) },
        { name: 'Credit', right: true, cell: (l) => l.side === 'credit' && money(l) },
      ]} />
      {list.data && <NewestFirst pages={pages} next={list.data.next} />}
    </>
  );
}

function Delete({ account }: { account: Account }) {
  const { makes } = useRights();
  const router = useRouter();
  const [ask, setAsk] = useState(false);
  const saving = useSaving('ledger.account.delete');
  if (!makes('ledger.account.delete')) return null;
  const run = async () => {
    const body = { version: account.version };
    const done = await saving.save({ id: account.id, ...body }, (header) => core.POST('/ledger/accounts/{id}/delete', { params: { path: { id: account.id }, header }, body }));
    setAsk(false);
    if (done) router.push('/accounting/chart-of-accounts');
  };
  return (
    <>
      <Went saving={saving} />
      <Button onClick={() => setAsk(true)}>Ask to delete</Button>
      <Confirm open={ask} title={`Delete ${accountName(account)}?`} action="Yes, ask for it" busy={saving.busy} onConfirm={() => void run()} onClose={() => setAsk(false)}>
        <p>This works only while nothing was booked on the account and no rule or activity uses it.</p>
      </Confirm>
    </>
  );
}
