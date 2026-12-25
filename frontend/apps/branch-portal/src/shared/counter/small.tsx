'use client';

import { useState } from 'react';
import Link from 'next/link';
import { Button, Card, Chip, Fields, Figures, Note, PageHead, Table, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount } from '@binas/staff-web/amounts';
import { sum } from '@binas/staff-web/accounts/words';
import { core } from '@binas/staff-web/core';
import { useFresh, useLoad, usePages, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { fullDay, fullTime, Loaded, NewestFirst } from '@binas/staff-web/parts';
import { useOffice } from '../cash/data';
import { OfficeTools } from '../cash/lists';
import { plain } from './data';

type Day = Schemas['UncheckedDay'];

/** The daily list of withdrawals without a second person. Somebody reads it each day and says so. */
export function SmallWithdrawals({ page }: {
  /** Where a receipt opens, when this kind of work has that page. */
  page?: string;
}) {
  const { office, choose } = useOffice();
  const [day, setDay] = useState('');
  const list = useLoad<Day>(`unchecked ${office?.id} ${day}`, async (signal) => (office ? core.GET('/counter/unchecked', { params: { query: { office: office.id, day: day || undefined } }, signal }) : {}));
  useFresh(list.again);
  return (
    <>
      <PageHead title="Small withdrawals" crumb={office?.name} />
      <OfficeTools office={office} choose={(o) => { setDay(''); choose(o); }} />
      <Loaded from={list}>{(d) => (
        <>
          <Fields><TextField label="Day" type="date" value={day || d.day} onChange={(e) => setDay(e.target.value)} /></Fields>
          <Read key={`${d.office.id} ${d.day}`} of={d} page={page} again={list.again} />
          <h2>Day by day</h2>
          <Days key={`${d.office.id} ${d.payments} ${d.read}`} office={d.office.id} currency={d.currency} open={setDay} />
        </>
      )}</Loaded>
    </>
  );
}

function Read({ of: d, page, again }: { of: Day; page?: string; again: () => void }) {
  const saving = useSaving();
  const may = useRights().makes('counter.unchecked.read');
  return (
    <>
      <Figures items={[
        { name: 'Withdrawals', value: String(d.payments), note: fullDay(d.day) }, { name: 'Together', value: sum(d.currency, d.total) },
        { name: 'Without a second person', value: sum(d.currency, d.alone), note: 'For one client in a day' },
      ]} />
      <Table label="Withdrawals that nobody checked" rows={d.items} rowKey={(r) => r.payment.id} empty="Nobody took out cash without a second person on this day." columns={[
        { name: 'Receipt', cell: ({ payment: p }) => (page ? <Link className="num" href={`${page}/${p.id}`}>{p.receipt}</Link> : <span className="num">{p.receipt}</span>) },
        { name: 'Time', cell: ({ payment: p }) => fullTime(p.at) },
        { name: 'Teller', cell: ({ payment: p }) => <>{p.teller.name}{p.drawer && <small>, {p.drawer}</small>}</> },
        { name: 'Client', cell: ({ payment: p }) => <>{p.account.name}<small>, {p.account.number}</small></> },
        { name: 'Amount', right: true, cell: ({ payment: p }) => <>{sum(p.currency, plain(p.amount))}{p.undone_by && <> <Chip tone="off">Taken back</Chip></>}</> },
        { name: 'This client on this day', right: true, cell: (r) => amount(r.client_day) },
        { name: 'Left without a second person', right: true, cell: (r) => amount(r.left) },
      ]} />
      <Card title="Read the list" right={d.payments > 0 && <Chip tone={d.read ? 'good' : 'wait'}>{d.read ? 'Read' : 'Not read yet'}</Chip>}>
        {d.readings?.map((r) => <p key={r.at}>{r.by} read {r.payments} on {fullTime(r.at)}.</p>)}
        {d.payments === 0 ? <p>There is nothing to read.</p>
          : d.read ? null
            : d.mine ? <Note>One of these is your own, so somebody else reads the list.</Note>
              : <p>Look at each line, and ask the teller when something is not clear. A payment that comes later opens the list again.</p>}
        {saving.problem && <Note tone="bad">{saving.problem.text}</Note>}
        {may && !d.read && !d.mine && d.payments > 0 && (
          <div className="row"><Button look="main" disabled={saving.busy} onClick={() => {
            const body = { office_id: d.office.id, day: d.day, payments: d.payments };
            void saving.save(body, (header) => core.POST('/counter/unchecked', { params: { header }, body })).then((ok) => { if (ok) again(); });
          }}>I read this list</Button></div>
        )}
      </Card>
    </>
  );
}

function Days({ office, currency, open }: { office: string; currency: string; open: (day: string) => void }) {
  const pages = usePages(office);
  const list = useLoad(`days ${office} ${pages.cursor}`, (signal) => core.GET('/counter/unchecked/days', { params: { query: { office, cursor: pages.cursor, limit: 14 } }, signal }));
  return (
    <>
      <Table label="Day by day" rows={list.data?.items} rowKey={(d) => d.day} problem={list.problem?.text} empty="There were none yet." columns={[
        { name: 'Day', cell: (d) => <button type="button" className="text-button" onClick={() => open(d.day)}>{fullDay(d.day)}</button> },
        { name: 'Withdrawals', right: true, cell: (d) => d.payments },
        { name: 'Together', right: true, cell: (d) => sum(currency, d.total) },
        { name: 'Status', cell: (d) => <Chip tone={d.read ? 'good' : 'bad'}>{d.read ? 'Read' : 'Not read'}</Chip> },
        { name: 'Read by', cell: (d) => (d.reading ? `${d.reading.by}, ${fullTime(d.reading.at)}` : '') },
      ]} />
      <NewestFirst pages={pages} next={list.data?.next} />
    </>
  );
}
