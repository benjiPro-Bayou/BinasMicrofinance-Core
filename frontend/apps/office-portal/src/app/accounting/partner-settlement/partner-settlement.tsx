'use client';

import Link from 'next/link';
import { Chip, Note, PageHead, Table } from '@binas/ui-web';
import { isNothing, money } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { useFresh, useLoad, usePages } from '@binas/staff-web/data';
import { fullTime, Loaded, NewestFirst } from '@binas/staff-web/parts';

export const home = '/accounting/partner-settlement';
export const useUnsettled = (id: string, until?: string) => useLoad(`unsettled ${id} ${until}`, (signal) => core.GET('/partners/{id}/unsettled', { params: { path: { id }, query: { until } }, signal }));

export function PartnerSettlement() {
  const list = useLoad('partners', (signal) => core.GET('/partners', { signal }));
  return (
    <>
      <PageHead title="Partner settlement" crumb="Settlement" />
      <Note>What is open between us and each partner, and how their reports fit to our payments.</Note>
      <Table label="Partners" rows={list.data?.items.filter((p) => p.out || p.in)} rowKey={(p) => p.id} problem={list.problem?.text} empty="No partner has settings yet." columns={[
        { name: 'Partner', cell: (p) => <Link href={`${home}/${p.id}`}>{p.name}</Link> },
        { name: 'Open now', cell: (p) => <Open id={p.id} /> },
      ]} />
      <h2>Settlements</h2>
      <MadeList />
    </>
  );
}

function Open({ id }: { id: string }) {
  const open = useUnsettled(id);
  return (
    <Loaded from={open}>{(u) => (
      <>
        {isNothing(u.net) ? 'Nothing' : <>{u.we_pay ? 'We pay' : 'The partner pays'} <span className="num whole">{money({ currency: u.currency, amount: u.net })}</span></>}
        {u.differences > 0 && <> <Chip tone="bad">{u.differences} {u.differences === 1 ? 'difference' : 'differences'}</Chip></>}
      </>
    )}</Loaded>
  );
}

export function MadeList({ partner }: { partner?: string }) {
  const key = `partner settlements ${partner}`;
  const pages = usePages(key);
  const list = useLoad(`${key} ${pages.cursor}`, (signal) => core.GET('/partner-settlements', { params: { query: { partner, cursor: pages.cursor, limit: 20 } }, signal }));
  useFresh(list.again);
  return (
    <>
      <Table label="Settlements" rows={list.data?.items} rowKey={(s) => s.id} problem={list.problem?.text} empty="Nothing was settled yet." columns={[
        { name: 'Transfer at our bank', cell: (s) => <Link className="num" href={`${home}/made/${s.id}`}>{s.reference}</Link> },
        { name: 'Time', cell: (s) => <span className="whole">{fullTime(s.at)}</span> },
        ...(partner ? [] : [{ name: 'Partner', cell: (s: { partner: { name: string } }) => s.partner.name }]),
        { name: 'Payments', right: true, cell: (s) => s.pieces },
        { name: 'Who paid', cell: (s) => (isNothing(s.net) ? 'Nobody' : s.we_pay ? 'We' : 'The partner') },
        { name: 'Amount', right: true, cell: (s) => money({ currency: s.currency, amount: s.moved }) },
      ]} />
      <NewestFirst pages={pages} next={list.data?.next} />
    </>
  );
}
