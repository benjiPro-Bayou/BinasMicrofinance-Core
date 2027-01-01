'use client';

import { Chip, Table } from '@binas/ui-web';
import { amount } from '../amounts';
import { core } from '../core';
import { useFresh, useLoad, usePages } from '../data';
import { fullTime, NewestFirst } from '../parts';

/** Money from other banks and wallets that is in accounts of clients of the offices within reach. */
export function ArrivalList({ partner, reference }: { partner?: string; reference?: string }) {
  const key = `partner arrivals ${partner} ${reference}`;
  const pages = usePages(key);
  const list = useLoad(`${key} ${pages.cursor}`, (signal) => core.GET('/partner-arrivals', { params: { query: { partner, reference: reference || undefined, cursor: pages.cursor, limit: 20 } }, signal }));
  useFresh(list.again);
  return (
    <>
      <Table label="Money from other banks" rows={list.data?.items} rowKey={(a) => a.id} problem={list.problem?.text} empty="None here." columns={[
        { name: 'Reference', cell: (a) => <><span className="num">{a.reference}</span><small>, theirs {a.partner_reference}</small></> },
        { name: 'Time', cell: (a) => <span className="whole">{fullTime(a.at)}</span> },
        { name: 'From', cell: (a) => <>{a.from_name}<small>{a.from_bank && `, ${a.from_bank}`}{a.from_number && `, ${a.from_number}`}</small></> },
        { name: 'To', cell: (a) => <>{a.account.name}<small>, {a.office.name}</small></> },
        { name: 'Through', cell: (a) => a.partner.name },
        { name: 'Amount', right: true, cell: (a) => <span className="num">{a.currency} {amount(a.amount)}</span> },
        { name: 'Settled', cell: (a) => (a.settled ? <Chip tone="good">Settled</Chip> : <Chip tone="wait">The partner owes it</Chip>) },
      ]} />
      <NewestFirst pages={pages} next={list.data?.next} />
    </>
  );
}
