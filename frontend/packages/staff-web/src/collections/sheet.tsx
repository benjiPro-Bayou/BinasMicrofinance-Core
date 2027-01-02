'use client';

import type { ReactNode } from 'react';
import Link from 'next/link';
import { Chip, Details, Figures, Table, type Tone } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount, money, plus } from '../amounts';
import { core } from '../core';
import { useLoad, usePages } from '../data';
import { fullDay, fullTime, NewestFirst } from '../parts';

export type Sheet = Schemas['CollectionSheet'];
export type SheetFull = Schemas['CollectionSheetFull'];
export type Client = Schemas['CollectionClient'];
export type Came = Schemas['Attendance'];

export const came: Record<Came, string> = { present: 'Present', late: 'Late', absent: 'Absent', leave: 'On leave' };
export const sheetStates: Record<Schemas['CollectionState'], [string, Tone]> = {
  open: ['Waits for the teller', 'wait'], received: ['Cash received', 'good'], returned: ['Given back', 'bad'], ended: ['Given up', 'off'],
};
export const from = (s: { group?: { name: string }; officer?: { name: string } }) => s.group?.name ?? `Clients of ${s.officer?.name ?? ''}`;

/** What a client can pay: a loan, or money into savings. The first line of a client says who it is and who came. */
export type Line = { key: string; client: Client; first: boolean; loan?: Client['loans'][number]; saving?: Client['savings'][number] };
export const linesOf = (clients: Client[]): Line[] => clients.flatMap((client) => {
  const lines = [...client.loans.map((loan) => ({ key: loan.id, client, loan })), ...client.savings.map((saving) => ({ key: saving.id, client, saving }))];
  return (lines.length > 0 ? lines : [{ key: client.client.id, client }]).map((l, n) => ({ ...l, first: n === 0 }));
});

export const whom = ({ client, first }: Line, link?: string) => (first
  ? <>{link ? <Link href={`${link}/${client.client.id}`}>{client.client.name}</Link> : <strong>{client.client.name}</strong>}<br /><span className="num soft">{client.number}</span></>
  : <span className="soft">{client.client.name}</span>);
export const what = ({ loan, saving }: Line) => (loan ? <>Loan <span className="num">{loan.number}</span>{loan.late_days > 0 && <><br /><Chip tone="bad">{loan.late_days} days late</Chip></>}</> : saving ? <>{saving.product}<br /><span className="num soft">{saving.number}</span></> : 'No loan or savings');

/** The sheets of the offices of somebody. */
export function SheetList({ home, state, mine }: { home: string; state?: Schemas['CollectionState']; mine?: boolean }) {
  const key = `sheets ${state} ${mine}`;
  const pages = usePages(key);
  const list = useLoad(`${key} ${pages.cursor}`, (signal) => core.GET('/collection-sheets', { params: { query: { state, mine: mine || undefined, limit: 25, cursor: pages.cursor } }, signal }));
  const today = useLoad('system', (signal) => core.GET('/system', { signal })).data?.business_date;
  return (
    <>
      <Table label="Collection sheets" rows={list.data?.items} rowKey={(s) => s.id} problem={list.problem?.text} empty="No collection sheet here." columns={[
        { name: 'From', cell: (s) => <Link href={`${home}/${s.id}`}>{from(s)}</Link> },
        { name: 'Day', cell: (s) => <>{fullDay(s.day)}{today && s.day < today && (s.state === 'open' || s.state === 'returned') && <><br /><Chip tone="bad">Cash not handed in</Chip></>}</> },
        { name: 'Payments', right: true, cell: (s) => s.lines },
        { name: 'Cash', right: true, cell: (s) => <strong>{money({ currency: s.currency, amount: s.total })}</strong> },
        { name: 'Written by', cell: (s) => s.by.name },
        { name: 'Office', cell: (s) => s.office.name },
        { name: 'State', cell: (s) => <><Chip tone={sheetStates[s.state][1]}>{sheetStates[s.state][0]}</Chip>{s.reason && <><br /><span className="soft">{s.reason}</span></>}</> },
      ]} />
      {list.data && <NewestFirst pages={pages} next={list.data.next} />}
    </>
  );
}

/** One sheet as it was written, with its payments when they are booked. */
export function SheetView({ of: { sheet: s, note, clients }, client, receipt }: { of: SheetFull; client?: string; receipt?: string }) {
  const lines = linesOf(clients);
  const attended = clients.some((c) => c.came);
  const due = plus(s.total.replace(/\d/g, '0'), ...lines.flatMap((l) => (l.loan ? [l.loan.due] : [])));
  const paid = (l: Line): ReactNode => {
    const { paid: sum, payment } = l.loan ?? l.saving ?? {};
    return sum && (receipt && payment ? <Link href={`${receipt}/${payment}`}>{amount(sum)}</Link> : amount(sum));
  };
  return (
    <div className="stack">
      <Figures items={[
        { name: 'Cash', value: money({ currency: s.currency, amount: s.total }) },
        { name: 'For loans', value: amount(s.loans), note: `${amount(due)} was due` },
        { name: 'Into savings', value: amount(s.savings) },
        ...(s.paid_out && /[1-9]/.test(s.paid_out) ? [{ name: 'Paid to clients', value: amount(s.paid_out), note: 'Taken off the cash' }] : []),
        ...(attended ? [{ name: 'Came', value: `${clients.filter((c) => c.came === 'present' || c.came === 'late').length} of ${clients.filter((c) => c.came).length}` }] : []),
      ]} />
      <Details items={[
        ['State', <Chip key="state" tone={sheetStates[s.state][1]}>{sheetStates[s.state][0]}</Chip>], ...(s.reason ? [['Why', s.reason] as [string, string]] : []),
        ['Day', fullDay(s.day)], ['Office', s.office.name], ['Written by', `${s.by.name}, ${fullTime(s.made_at)}${s.from_field ? ', from the field app' : ''}`],
        ...(s.received_by ? [['Cash counted by', `${s.received_by}, ${fullTime(s.received_at!)}`] as [string, string]] : []), ...(note ? [['Note', note] as [string, string]] : []),
      ]} />
      <Table label="Payments" rows={lines} rowKey={(l) => l.key} total={['Total', '', amount(due), amount(plus(s.loans, s.savings)), ...(attended ? [''] : [])]} columns={[
        { name: 'Client', cell: (l) => whom(l, client) }, { name: 'For', cell: (l) => ('paid' in (l.loan ?? l.saving ?? {}) ? what(l) : '') },
        { name: 'Due', right: true, cell: (l) => l.loan && amount(l.loan.due) }, { name: 'Paid', right: true, cell: paid },
        ...(attended ? [{ name: 'Attendance', cell: (l: Line) => l.first && l.client.came && came[l.client.came] }] : []),
      ]} />
    </div>
  );
}
