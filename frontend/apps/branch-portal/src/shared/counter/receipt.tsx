'use client';

import Link from 'next/link';
import { Printer } from 'lucide-react';
import { Button, ButtonLink, Card, Chip, Note, PageHead, Table } from '@binas/ui-web';
import type { ReactNode } from 'react';
import { amount, isNothing } from '@binas/staff-web/amounts';
import { sum } from '@binas/staff-web/accounts/words';
import { core } from '@binas/staff-web/core';
import { useLoad } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { useLook } from '@binas/staff-web/look';
import { fullDay, fullTime, Loaded } from '@binas/staff-web/parts';
import { nameOf, plain, type Payment } from './data';

export const usePayment = (id: string) => useLoad(`payment ${id}`, (signal) => core.GET('/counter/payments/{id}', { params: { path: { id } }, signal }));

/** The facts of a payment, on paper and on the screen. */
export function Facts({ of: p, page }: { of: Payment; page: (id: string) => string }) {
  // Who pays to an alias does not learn the whole name, the account or its balance.
  const hidden = p.kind === 'deposit' && p.through;
  const rows: [string, ReactNode][] = [
    ['Receipt', <span key="r" className="num">{p.receipt}</span>], ['Day', fullDay(p.day)], ['Time', fullTime(p.at)], ...(hidden ? [['To', hidden] as [string, string]] : [['Client', p.account.name], [p.kind === 'loan' ? 'Loan' : 'Account', <span key="a" className="num">{p.account.number}</span>]] as [string, ReactNode][]),
    ...(p.to ? [['To', p.through ?? `${p.to.name}, ${p.to.number}`] as [string, string]] : []),
    ...(p.cheque ? [['Cheque', p.cheque] as [string, string]] : []),
    ...(isNothing(p.charges) ? [] : [['Charges and tax', sum(p.currency, p.charges)] as [string, string]]),
    ...(p.rounded ? [['Of it rounded up, no coin is smaller', sum(p.currency, p.rounded)] as [string, string]] : []),
    ...(hidden ? [] : [[p.kind === 'loan' ? 'Principal left after it' : 'Balance after it', sum(p.currency, p.balance)] as [string, string]]),
    ...(p.person ? [['Paid in by', p.person] as [string, string]] : []), ...(p.note ? [['Note', p.note] as [string, string]] : []),
    ['Served by', `${p.teller.name}${p.drawer ? `, ${p.drawer}` : ''}`], ['Office', p.office.name],
    ...(p.undoes ? [['Takes back the receipt', <Link key="u" className="num" href={page(p.undoes.id)}>{p.undoes.receipt ?? 'of the back office'}</Link>] as [string, ReactNode]] : []),
    ...(p.undone_by ? [['Taken back by the receipt', p.undone_by.receipt ? <Link key="b" className="num" href={page(p.undone_by.id)}>{p.undone_by.receipt}</Link> : 'the back office'] as [string, ReactNode]] : []),
  ];
  return <Table label="Receipt" rows={rows} rowKey={(r) => r[0]} columns={[{ name: 'What', cell: (r) => r[0] }, { name: 'Value', cell: (r) => r[1] }]} />;
}

/** A receipt has its number only once, and it is given only after the payment is booked. */
export function Receipt({ id, home, pay, undo }: { id: string; home: [name: string, path: string];
  /** The cash still lies in the drawer. */
  pay?: boolean; undo?: (p: Payment) => ReactNode }) {
  const payment = usePayment(id);
  const look = useLook();
  const { makes } = useRights();
  const page = (other: string) => `${home[1]}/${other}`;
  return (
    <>
      <PageHead title="Receipt" crumb={<Link href={home[1]}>{home[0]}</Link>}>
        <Button icon={Printer} onClick={() => print()}>Print receipt</Button>
        {makes('counter.deposit.make') && <ButtonLink look="main" href="/teller">Next client</ButtonLink>}
      </PageHead>
      <Loaded from={payment}>{(p) => (
        <div className="receipt">
          {pay && <div className="no-print"><Note tone="good">It is booked. Pay {p.currency} {amount(plain(p.amount))} now.</Note></div>}
          <Card title={look.name} right={p.undone_by ? <Chip tone="off">Taken back</Chip> : <Chip tone="good">Booked</Chip>}>
            <p className="figure"><strong className="num">{p.currency} {amount(plain(p.amount))}</strong></p>
            <p>{nameOf(p)}</p>
            {p.elsewhere && <Note>A client of another branch.</Note>}
            <Facts of={p} page={page} />
            <p className="soft">Thank you. Keep this receipt.</p>
          </Card>
          {undo?.(p)}
        </div>
      )}</Loaded>
    </>
  );
}
