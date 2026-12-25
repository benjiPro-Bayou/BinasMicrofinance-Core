'use client';

import Link from 'next/link';
import { useSearchParams } from 'next/navigation';
import { useState } from 'react';
import { ButtonLink, Chip, FindField, Note, PageHead, SearchBox, SelectField, Table, Tools, type Choice, type Tone } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { findOffices, useCalm, useLoad, usePages } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { fullDay, NewestFirst } from '@binas/staff-web/parts';

export type Debt = Schemas['PossibleDebt'];
export const home = '/accounting/possible-debts';
export const kinds: Record<Debt['kind'], string> = { guarantee: 'Guarantee', letter_of_credit: 'Letter of credit', credit_line: 'Unused credit line' };
export const named = (rows: Record<string, string>) => Object.entries(rows).map(([value, name]) => ({ value, name }));

const states: Record<Debt['state'], [string, Tone]> = { open: ['Open', 'info'], over: ['Last day passed', 'bad'], used: ['Used', 'off'], ended: ['Ended', 'off'] };
export const StateOf = ({ of }: { of: Debt }) => <Chip tone={states[of.state][1]}>{states[of.state][0]}</Chip>;

const lists = { open: 'All open', over: 'Last day passed', closed: 'Used or ended' };

/** What may become a debt of a client one day. It stands outside the balance sheet. */
export function PossibleDebts() {
  const { makes } = useRights();
  const client = useSearchParams().get('client') ?? undefined;
  const [text, setText] = useState('');
  const [which, setWhich] = useState<keyof typeof lists>('open');
  const [kind, setKind] = useState<Debt['kind'] | ''>('');
  const [below, setBelow] = useState<Choice>();
  const query = { list: which, kind: kind || undefined, below: below?.id, client, search: useCalm(text).trim() || undefined };
  const key = JSON.stringify(query);
  const pages = usePages(key);
  const list = useLoad(`possible debts ${key}${pages.cursor}`, (signal) => core.GET('/possible-debts', { params: { query: { ...query, cursor: pages.cursor } }, signal }));
  return (
    <>
      <PageHead title="Possible debts" crumb="Period end">{makes('possible.debt.save') && <ButtonLink look="main" href={`${home}/new`}>Write one down</ButtonLink>}</PageHead>
      <Note>Guarantees, letters of credit and credit lines are no debt yet. They stand under the <Link href="/accounting/balance-sheet">balance sheet</Link> and count in the lending limits of the client until somebody says that they were used or ended.</Note>
      <Tools>
        <SearchBox label="Number or client" value={text} onChange={setText} />
        <SelectField hideLabel label="Which" value={which} onChange={(e) => setWhich(e.target.value as typeof which)} options={named(lists)} />
        <SelectField hideLabel label="Kind" value={kind} onChange={(e) => setKind(e.target.value as typeof kind)} options={[{ value: '', name: 'All kinds' }, ...named(kinds)]} />
        <FindField hideLabel label="Below" placeholder="Below any office" value={below} onChange={setBelow} find={findOffices} />
      </Tools>
      <Table label="Possible debts" rows={list.data?.items} rowKey={(d) => d.id} problem={list.problem?.text} empty="None fits this search." columns={[
        { name: 'Number', cell: (d) => <Link href={`${home}/${d.id}`} className="num">{d.number}</Link> },
        { name: 'Kind', cell: (d) => kinds[d.kind] },
        { name: 'Client', cell: (d) => d.client.name },
        { name: 'Office', cell: (d) => d.office.name },
        { name: 'Can still come', right: true, cell: (d) => `${d.currency} ${amount(d.left)}` },
        { name: 'Security', right: true, cell: (d) => amount(d.security) },
        { name: which === 'closed' ? 'Closed on' : 'Last day', cell: (d) => fullDay(which === 'closed' ? d.closed_on! : d.ends_on) },
        { name: 'State', cell: (d) => <><StateOf of={d} />{d.waits && <small> Request {d.waits.number} waits</small>}</> },
      ]} />
      <NewestFirst pages={pages} next={list.data?.next} order={which === 'closed' ? 'The last one first' : 'The one that ends first on top'} />
    </>
  );
}
