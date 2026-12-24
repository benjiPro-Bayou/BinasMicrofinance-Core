'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, Chip, PageHead, Pills, SearchBox, Table, Tabs, Tools } from '@binas/ui-web';
import { AccountForm } from '../../../shared/account-form';
import { accountName, kinds, manuals, useChart, type Account, type Kind } from '@binas/staff-web/ledger';
import { Can } from '@binas/staff-web/me';
import { Loaded } from '@binas/staff-web/parts';

const link = (a: Account) => <Link href={`/accounting/chart-of-accounts/${a.id}`}>{accountName(a)}</Link>;

export function Chart() {
  const [open, setOpen] = useState(0);
  const chart = useChart();
  return (
    <>
      <PageHead title="Chart of accounts" crumb="Ledger"><Can make="ledger.account.save"><Button look="main" onClick={() => setOpen(2)}>New account</Button></Can></PageHead>
      <Loaded from={chart}>{({ items }) => (
        <Tabs label="Chart of accounts" open={open} onOpen={setOpen} items={[
          { name: 'List', content: <List accounts={items} /> },
          { name: 'Tree', content: <Tree accounts={items} /> },
          { name: 'New account', content: <AccountForm accounts={items} done={chart.again} /> },
        ]} />
      )}</Loaded>
    </>
  );
}

function List({ accounts }: { accounts: Account[] }) {
  const [text, setText] = useState('');
  const [kind, setKind] = useState<Kind | 'all'>('all');
  const words = text.toLowerCase().split(/\s+/);
  const rows = accounts.filter((a) => (kind === 'all' || a.kind === kind) && words.every((w) => `${accountName(a)} ${a.tag ?? ''}`.toLowerCase().includes(w)));
  return (
    <>
      <Tools><SearchBox label="Account name, code or tag" value={text} onChange={setText} /></Tools>
      <Pills label="Kind" value={kind} onChange={setKind} options={[{ value: 'all', name: 'All kinds' }, ...(Object.keys(kinds) as Kind[]).map((k) => ({ value: k, name: kinds[k] }))]} />
      <Table label="Accounts" rows={rows} rowKey={(a) => a.id} empty="No account fits this search." columns={[
        { name: 'Account', cell: link },
        { name: 'Kind', cell: (a) => kinds[a.kind] },
        { name: 'Use', cell: (a) => a.header ? 'Header' : 'Detail' },
        { name: 'Entries by hand', cell: (a) => manuals[a.manual] },
        { name: 'Tag', cell: (a) => a.tag },
        { name: 'Status', cell: (a) => a.status === 'active' ? <Chip tone="good">Active</Chip> : <Chip tone="off">Disabled</Chip> },
      ]} />
    </>
  );
}

const Tree = ({ accounts }: { accounts: Account[] }) => <div className="table-box tree"><Branch accounts={accounts} /></div>;

function Branch({ accounts, parent }: { accounts: Account[]; parent?: string }) {
  const here = accounts.filter((a) => a.parent_id === parent);
  if (!here.length) return null;
  return <ul>{here.map((a) => <li key={a.id}>{a.header ? <b>{link(a)}</b> : link(a)}{a.status === 'disabled' && ' (disabled)'}<Branch accounts={accounts} parent={a.id} /></li>)}</ul>;
}
