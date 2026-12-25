'use client';

import Link from 'next/link';
import { useState } from 'react';
import { ButtonLink, Chip, FindField, Note, PageHead, Pills, SearchBox, Table, Tools, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { homeOf, kinds, placeOfAccount, statuses, sum, type Account, type Kind } from '@binas/staff-web/accounts/words';
import { core } from '@binas/staff-web/core';
import { findOffices, findStaff, useCalm, useLoad, usePages } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { fullDay, NewestFirst } from '@binas/staff-web/parts';

type Query = { status?: Schemas['AccountStatus']; staff?: string; soon?: boolean };
const views: Record<string, [name: string, query: Query, only?: 'savings' | 'deposits']> = {
  all: ['All', {}], pending: ['Wait for the first deposit', { status: 'pending' }], active: ['Active', { status: 'active' }], soon: ['End within 30 days', { soon: true }, 'deposits'],
  dormant: ['Dormant', { status: 'dormant' }, 'savings'], unclaimed: ['Unclaimed', { status: 'unclaimed' }, 'savings'], nobody: ['With nobody', { staff: 'nobody' }], closed: ['Closed', { status: 'closed' }],
};
const inDays = (from: string, days: number) => new Date(Date.parse(`${from}T00:00:00Z`) + days * 86_400_000).toISOString().slice(0, 10);

export const State = ({ of }: { of: Pick<Account, 'status' | 'blocked'> }) => (
  <>
    <Chip tone={statuses[of.status][1]}>{statuses[of.status][0]}</Chip>
    {of.blocked && of.status !== 'closed' && of.status !== 'withdrawn' && <> <Chip tone="bad">Blocked</Chip></>}
  </>
);

export function AccountsPage({ kind }: { kind: Kind }) {
  const { makes, sees } = useRights();
  const [, many] = kinds[kind];
  return (
    <>
      <PageHead title={many}>
        {makes('accounts.account.open') && <ButtonLink look="main" href={`${homeOf(kind)}/new`}>New {kinds[kind][0].toLowerCase()}</ButtonLink>}
        {sees('imports.file.view') && <ButtonLink href="/administration/all-organization/bulk-import">Import</ButtonLink>}
      </PageHead>
      <List kind={kind} />
    </>
  );
}

function List({ kind }: { kind: Kind }) {
  const [text, setText] = useState('');
  const [view, setView] = useState('all');
  const [below, setBelow] = useState<Choice>();
  const [staff, setStaff] = useState<Choice>();
  const today = useLoad('system', (signal) => core.GET('/system', { signal })).data?.business_date;
  const search = useCalm(text);
  const { soon, ...chosen } = views[view]![1];
  const query = { kind, staff: staff?.id, ...chosen, ends_by: soon && today ? inDays(today, 30) : undefined, search: search || undefined, below: below?.id, limit: 25 };
  const key = JSON.stringify(query);
  const pages = usePages(key);
  const list = useLoad(`${key}${pages.cursor}`, (signal) => core.GET('/accounts', { params: { query: { ...query, cursor: pages.cursor } }, signal }));
  const deposits = kind !== 'savings';
  return (
    <>
      <Pills label="Which accounts" value={view} onChange={setView} options={Object.entries(views).filter(([, [, , only]]) => !only || (only === 'deposits') === deposits).map(([value, [name]]) => ({ value, name }))} />
      <Tools>
        <SearchBox label="Client or account number" value={text} onChange={setText} />
        <FindField hideLabel label="Office" placeholder="All offices" value={below} onChange={setBelow} find={findOffices} />
        {view !== 'nobody' && <FindField hideLabel label="Looked after by" placeholder="All staff" value={staff} onChange={setStaff} find={findStaff} />}
      </Tools>
      <AccountTable label={kinds[kind][1]} rows={list.data?.items} problem={list.problem?.text} deposits={deposits} empty="No account fits this search." />
      {list.data && <NewestFirst pages={pages} next={list.data.next} />}
    </>
  );
}

export const AccountTable = ({ label, rows, problem, deposits, empty, withKind, client }: { label: string; rows?: Account[]; problem?: string; deposits?: boolean; empty: string; withKind?: boolean; client?: string }) => (
  <Table label={label} rows={rows} rowKey={(a) => a.id} problem={problem} empty={empty} columns={[
    { name: 'Account', cell: (a) => <Link href={placeOfAccount(a)}><span className="num">{a.number}</span></Link> },
    ...(client ? [] : [{ name: 'Client', cell: (a: Account) => a.client.name }]),
    { name: 'Product', cell: (a) => <>{a.product.name}{withKind && a.kind !== 'savings' && <span className="soft"> {kinds[a.kind][0]}</span>}</> },
    { name: 'Balance', right: true, cell: (a) => sum(a.currency, a.balance) },
    ...(deposits ? [] : [{ name: 'Can be taken out', right: true, cell: (a: Account) => sum(a.currency, a.available) }]),
    ...(deposits || withKind ? [{ name: 'Ends on', cell: (a: Account) => (a.ends_on ? fullDay(a.ends_on) : '') }] : [{ name: 'Last used', cell: (a: Account) => fullDay(a.used_on) }]),
    ...(client ? [{ name: 'Role', cell: (a: Account) => (a.client.id === client ? 'Owner' : `With ${a.client.name}`) }] : [{ name: 'Office', cell: (a: Account) => a.office.name }]),
    { name: 'Status', cell: (a) => <State of={a} /> },
  ]} />
);

/** What one client has, as a tab of the client. */
export function AccountsOfClient({ id, open }: { id: string; open: boolean }) {
  const { makes, sees } = useRights();
  const accounts = useLoad(`accounts ${id}`, (signal) => core.GET('/accounts', { params: { query: { client: id, limit: 100 } }, signal }));
  const shares = sees('shares.account.view');
  return (
    <>
      {open && (
        <div className="row">
          {makes('accounts.account.open') && Object.entries(kinds).map(([kind, [one]]) => <ButtonLink key={kind} href={`${homeOf(kind as Kind)}/new?client=${id}`}>New {one.toLowerCase()}</ButtonLink>)}
          {makes('shares.trade.make') && <ButtonLink href={`/back-office/shares/new?client=${id}`}>Buy shares</ButtonLink>}
        </div>
      )}
      <AccountTable label="Savings and deposits" rows={accounts.data?.items} problem={accounts.problem?.text} withKind client={id} empty="This client has no accounts yet." />
      {accounts.data?.next && <Note>These are the newest 100. The others are in the lists of accounts.</Note>}
      {shares && <SharesOf id={id} />}
    </>
  );
}

function SharesOf({ id }: { id: string }) {
  const list = useLoad(`shares ${id}`, (signal) => core.GET('/share-accounts', { params: { query: { client: id, limit: 100 } }, signal }));
  if (!list.data?.items.length) return null;
  return (
    <Table label="Member shares" rows={list.data.items} rowKey={(a) => a.id} columns={[
      { name: 'Account', cell: (a) => <Link href={`/back-office/shares/${a.id}`}><span className="num">{a.number}</span></Link> }, { name: 'Product', cell: (a) => a.product.name },
      { name: 'Shares', right: true, cell: (a) => a.shares }, { name: 'Worth today', right: true, cell: (a) => sum(a.currency, a.value) }, { name: 'Status', cell: (a) => <Chip tone={a.status === 'active' ? 'good' : 'off'}>{a.status === 'active' ? 'Active' : 'Closed'}</Chip> },
    ]} />
  );
}
