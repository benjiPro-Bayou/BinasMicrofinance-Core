'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Chip, Pills, Table } from '@binas/ui-web';
import { money } from '../amounts';
import { core } from '../core';
import { useFresh, useLoad, usePages } from '../data';
import { fullTime, NewestFirst } from '../parts';
import { states, type Payment } from './words';

type Which = Payment['state'] | 'all';
const names: Record<Which, string> = { all: 'All', unknown: 'On hold', approved: 'Approved', sending: 'On their way', paid: 'Paid', failed: 'Came back' };

/** Payments to other banks and wallets that the offices within reach asked for, or whose clients they belong to. */
export function PaymentList({ page, partner, settlement, reference, service, first = 'all' }: { page: (id: string) => string; partner?: string; settlement?: string; reference?: string; service?: Payment['service']; first?: Which }) {
  const [state, setState] = useState<Which>(first);
  const key = `partner payments ${partner} ${settlement} ${reference} ${service} ${state}`;
  const pages = usePages(key);
  const list = useLoad(`${key} ${pages.cursor}`, (signal) => core.GET('/partner-payments', { params: { query: { partner, settlement, reference: reference || undefined, service, state: state === 'all' ? undefined : state, cursor: pages.cursor, limit: 20 } }, signal }));
  useFresh(list.again);
  return (
    <>
      {!settlement && <Pills label="Which ones" value={state} onChange={setState} options={(['all', 'unknown', 'sending', 'paid', 'failed'] as const).map((value) => ({ value, name: names[value] }))} />}
      <Table label={service === 'bill' ? 'Bills' : 'Payments to other banks'} rows={list.data?.items} rowKey={(p) => p.id} problem={list.problem?.text} empty="None here." columns={[
        { name: 'Reference', cell: (p) => <Link className="num" href={page(p.id)}>{p.reference}</Link> },
        { name: 'Time', cell: (p) => <span className="whole">{fullTime(p.at)}</span> },
        { name: 'From', cell: (p) => <>{p.account?.name ?? p.visitor?.name}<small>, {p.office.name}</small></> },
        { name: 'To', cell: (p) => <>{p.name}{p.name !== p.bank.name && <small>, {p.bank.name}</small>}</> },
        { name: 'Through', cell: (p) => p.partner.name },
        { name: 'Amount', right: true, cell: (p) => money(p.cost) },
        { name: 'Status', cell: (p) => { const [name, tone] = states[p.state]; return <><Chip tone={tone}>{name}</Chip>{p.waits && <small> Request {p.waits.number} waits</small>}</>; } },
      ]} />
      <NewestFirst pages={pages} next={list.data?.next} />
    </>
  );
}
