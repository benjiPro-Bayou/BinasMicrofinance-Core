'use client';

import Link from 'next/link';
import { useState } from 'react';
import { ButtonLink, Chip, FindField, PageHead, SearchBox, SelectField, Table, Tools, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { findOffices, findStaff, useCalm, useLoad, usePages } from '@binas/staff-web/data';
import { zero } from '@binas/staff-web/loans/parts';
import { loanStates, placeOfLoan, some } from '@binas/staff-web/loans/words';
import { useRights } from '@binas/staff-web/me';
import { fullDay, NewestFirst } from '@binas/staff-web/parts';
import { home as applications } from './edit';

type Status = Schemas['LoanStatus'];

/** Whether a loan is paid as agreed. */
export function LoanState({ of: l }: { of: Schemas['Loan'] }) {
  if (l.status !== 'active') return <Chip tone={loanStates[l.status][1]}>{loanStates[l.status][0]}</Chip>;
  if (!l.late_days) return <Chip tone="good">On time</Chip>;
  return <Chip tone={l.late_days > 30 ? 'bad' : 'wait'}>{some(l.late_days, 'day')} late</Chip>;
}

export function Loans() {
  const { sees } = useRights();
  const [text, setText] = useState('');
  const [below, setBelow] = useState<Choice>();
  const [officer, setOfficer] = useState<Choice>();
  const [status, setStatus] = useState<Status | 'late' | ''>('active');
  const search = useCalm(text);
  const query = { search: search || undefined, below: below?.id, officer: officer?.id, late: status === 'late' || undefined, status: status === 'late' ? undefined : status || undefined, limit: 25 };
  const key = JSON.stringify(query);
  const pages = usePages(key);
  const list = useLoad(`${key}${pages.cursor}`, (signal) => core.GET('/loans', { params: { query: { ...query, cursor: pages.cursor } }, signal }));
  return (
    <>
      <PageHead title="Loans" crumb="Loans">{sees('loans.application.view') && <ButtonLink href={applications}>Applications</ButtonLink>}</PageHead>
      <Tools>
        <SearchBox label="Client or number of the loan" value={text} onChange={setText} />
        <SelectField hideLabel label="Status" value={status} onChange={(e) => setStatus(e.target.value as Status)} options={[{ value: 'active', name: 'Running' }, { value: 'late', name: 'Late' }, { value: 'closed', name: 'Paid back' }, { value: 'cancelled', name: 'Given back' }, { value: 'written_off', name: 'Written off' }, { value: 'sold', name: 'Sold' }, { value: '', name: 'All loans' }]} />
        <FindField hideLabel label="Office" placeholder="All offices" value={below} onChange={setBelow} find={findOffices} />
        <FindField hideLabel label="Loan officer" placeholder="All loan officers" value={officer} onChange={setOfficer} find={findStaff} />
      </Tools>
      <LoanTable rows={list.data?.items} problem={list.problem?.text} />
      {list.data && <NewestFirst pages={pages} next={list.data.next} />}
    </>
  );
}

export function LoanTable({ rows, problem }: { rows?: Schemas['Loan'][]; problem?: string }) {
  return (
    <Table label="Loans" rows={rows} rowKey={(l) => l.id} problem={problem} empty="No loan fits this search." columns={[
      { name: 'Loan', cell: (l) => <Link className="num" href={placeOfLoan(l.id)}>{l.number}</Link> },
      { name: 'Client', cell: (l) => <>{l.client.name}{l.group && <><br /><span className="soft">{l.group.name}</span></>}</> },
      { name: 'Product', cell: (l) => l.product.name },
      { name: 'Loan amount', right: true, cell: (l) => <>{amount(l.amount)}<br /><span className="soft">{l.currency}</span></> },
      { name: 'Balance', right: true, cell: (l) => amount(l.balance) },
      { name: 'Late amount', right: true, cell: (l) => (zero(l.late) ? '' : <strong>{amount(l.late)}</strong>) },
      { name: 'Next payment', cell: (l) => l.next_on && <>{fullDay(l.next_on)}<br /><span className="soft">{amount(l.next_amount ?? '')}</span></> },
      { name: 'Status', cell: (l) => <LoanState of={l} /> },
      { name: 'Office', cell: (l) => l.office.name },
    ]} />
  );
}
