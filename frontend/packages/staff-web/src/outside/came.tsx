'use client';

import Link from 'next/link';
import { Card, Chip, Details, Note, Table } from '@binas/ui-web';
import { amount, isNothing, minus, money } from '../amounts';
import { core } from '../core';
import { useFresh, useLoad, usePages } from '../data';
import { fullTime, Loaded, NewestFirst, SentForApproval } from '../parts';
import { SendBack } from './back';
import { DisputesAbout } from './disputes';
import { pages as at, states } from './words';

/** Money from other banks and wallets that is in accounts of clients of the offices within reach. */
export function ArrivalList({ partner, settlement, reference }: { partner?: string; settlement?: string; reference?: string }) {
  const key = `partner arrivals ${partner} ${settlement} ${reference}`;
  const pages = usePages(key);
  const list = useLoad(`${key} ${pages.cursor}`, (signal) => core.GET('/partner-arrivals', { params: { query: { partner, settlement, reference: reference || undefined, cursor: pages.cursor, limit: 20 } }, signal }));
  useFresh(list.again);
  return (
    <>
      <Table label="Money from other banks" rows={list.data?.items} rowKey={(a) => a.id} problem={list.problem?.text} empty="None here." columns={[
        { name: 'Reference', cell: (a) => <><Link className="num" href={at.arrival(a.id)}>{a.reference}</Link><small>, theirs {a.partner_reference}</small></> },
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

/** Money that came from another bank, and what went back of it. */
export function OneArrival({ id }: { id: string }) {
  const one = useLoad(`partner arrival ${id}`, (signal) => core.GET('/partner-arrivals/{id}', { params: { path: { id } }, signal }));
  useFresh(one.again);
  return (
    <Loaded from={one}>{(a) => (
      <div className="stack">
        <Card title={money(a)} right={a.settled ? <Chip tone="good">Settled</Chip> : <Chip tone="wait">The partner owes it</Chip>}>
          <Details items={[
            ['Reference', <span key="r" className="num">{a.reference}</span>], ['Reference of the partner', <span key="t" className="num">{a.partner_reference}</span>], ['Time', fullTime(a.at)], ['Through', a.partner.name],
            ['From', [a.from_name, a.from_bank, a.from_number].filter(Boolean).join(', ')], ['To', `${a.account.name}, ${a.account.number}`], ['Office', a.office.name], ...(a.payer ? [['Paid for', a.payer] as [string, string]] : []), ...(a.note ? [['What for', a.note] as [string, string]] : []),
            ...(isNothing(a.returned) ? [] : [['Went back', money({ currency: a.currency, amount: a.returned })], ['Left', money({ currency: a.currency, amount: minus(a.amount, a.returned) })]] as [string, string][]),
          ]} />
        </Card>
        {a.sent_back.length > 0 && <Table label="Sent back" rows={a.sent_back} rowKey={(p) => p.id} columns={[
          { name: 'Reference', cell: (p) => <Link className="num" href={at.payment(p.id)}>{p.reference}</Link> },
          { name: 'Time', cell: (p) => <span className="whole">{fullTime(p.at)}</span> },
          { name: 'Why', cell: (p) => p.note },
          { name: 'Amount', right: true, cell: (p) => money({ currency: p.cost.currency, amount: p.cost.arrives }) },
          { name: 'Status', cell: (p) => <Chip tone={states[p.state][1]}>{states[p.state][0]}</Chip> },
        ]} />}
        {a.waits && <Note tone="wait"><SentForApproval of={a.waits} /></Note>}
        <SendBack of={a} again={one.again} />
        <DisputesAbout arrival={a.id} currency={a.currency} most={minus(a.amount, a.returned)} />
      </div>
    )}</Loaded>
  );
}
