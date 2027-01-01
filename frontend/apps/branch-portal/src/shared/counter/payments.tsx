'use client';

import Link from 'next/link';
import { Chip, Table, type Column } from '@binas/ui-web';
import { money } from '@binas/staff-web/amounts';
import { fullTime } from '@binas/staff-web/parts';
import type { Problem } from '@binas/staff-web/problems';
import { cameIn, nameOf, plain, type Payment } from './data';

const State = ({ of: p }: { of: Payment }) => (p.undone_by ? <Chip tone="off">Taken back</Chip> : p.undoes ? <Chip tone="wait">Takes one back</Chip> : <Chip tone="good">Booked</Chip>);

/** Payments at the counter, the newest first. A payment that was taken back stays in the list, and so does its opposite. */
export function Payments({ label, from, page, office, right, short, empty = 'No payments yet.' }: {
  label: string; from: { data?: { items: Payment[] }; problem?: Problem };
  /** Where one payment opens. */
  page: (id: string) => string;
  /** With the teller, for whoever looks after several drawers. */
  office?: boolean;
  right?: Column<Payment>; empty?: string;
  /** Beside other things, and only of today. */
  short?: boolean;
}) {
  const sum = (p: Payment) => money({ currency: p.currency, amount: plain(p.amount) });
  return (
    <Table label={label} rows={from.data?.items} rowKey={(p) => p.id} problem={from.problem?.text} empty={empty} columns={[
      { name: 'Receipt', cell: (p) => <Link className="num" href={page(p.id)}>{p.receipt}</Link> },
      { name: 'Time', cell: (p) => { const [day, clock] = fullTime(p.at).split(', '); return short ? clock : <><span className="whole">{day}</span> <small>{clock}</small></>; } },
      ...(office ? [{ name: 'Teller', cell: (p: Payment) => <>{p.teller.name}{p.drawer && <small>, {p.drawer}</small>}</> }] : []),
      { name: 'Client', cell: (p) => (p.kind === 'deposit' && p.through) || <>{p.account.name}{!short && <small>, {p.account.number}</small>}</> },
      { name: 'What', cell: (p) => <>{nameOf(p)}{p.to && <small> to {p.through ?? p.to.name}</small>}</> },
      { name: 'Cash in', right: true, cell: (p) => (p.cash && cameIn(p) ? sum(p) : '') },
      { name: 'Cash out', right: true, cell: (p) => (p.cash && !cameIn(p) ? sum(p) : '') },
      ...(short ? [] : [
        { name: 'Without cash', right: true, cell: (p: Payment) => (p.cash ? '' : money(p)) },
        { name: 'Status', cell: (p: Payment) => <State of={p} /> },
      ]),
      ...(right ? [right] : []),
    ]} />
  );
}
