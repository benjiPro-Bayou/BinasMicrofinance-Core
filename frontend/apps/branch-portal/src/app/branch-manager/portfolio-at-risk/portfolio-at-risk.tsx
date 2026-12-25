'use client';

import { useState } from 'react';
import { Bars, Button, Card, Chip, Figures, FindField, Note, PageHead, SelectField, Table, Tools, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { findOffices, findStaff, useLoad, usePages } from '@binas/staff-web/data';
import { useCurrencies } from '@binas/staff-web/ledger';
import { daysLate, placeOfLoan, some } from '@binas/staff-web/loans/words';
import { fullDay, Loaded, NewestFirst } from '@binas/staff-web/parts';
import { PortalLink } from '@binas/staff-web/portal';

type Risk = Schemas['LoanRisk'];
type Days = Schemas['LoanRiskDays'];
type Place = { currency: string; below?: string; officer?: string };

/** The loans that are late, in the own offices. The core works the figures out from the same loans that the list below shows. */
export function PortfolioAtRisk() {
  const currencies = useCurrencies();
  const [chosen, setCurrency] = useState('');
  const [below, setBelow] = useState<Choice>();
  const [officer, setOfficer] = useState<Choice>();
  const currency = chosen || currencies.base;
  const place = { currency: currency ?? '', below: below?.id, officer: officer?.id };
  const key = JSON.stringify(place);
  const risk = useLoad<Risk>(`risk ${key}`, async (signal) => (currency ? core.GET('/loan-risk', { params: { query: place }, signal }) : {}));
  return (
    <>
      <PageHead title="Portfolio at risk" crumb="Portfolio" />
      <Tools>
        <FindField hideLabel label="Office" placeholder="All my offices" value={below} onChange={setBelow} find={findOffices} />
        <FindField hideLabel label="Loan officer" placeholder="All loan officers" value={officer} onChange={setOfficer} find={findStaff} />
        {currencies.items.length > 1 && <SelectField hideLabel label="Currency" value={currency} onChange={(e) => setCurrency(e.target.value)} options={currencies.items.map((c) => ({ value: c.code, name: `${c.code} ${c.name}` }))} />}
      </Tools>
      <Loaded from={risk}>{(r) => <Shown key={key} r={r} place={place} alone={!!officer} />}</Loaded>
    </>
  );
}

function Shown({ r, place, alone }: { r: Risk; place: Place; alone: boolean }) {
  const { total: t, by_days: groups } = r;
  const [days, setDays] = useState<Days>();
  const worst = groups.at(-1)!;
  return (
    <>
      <Figures items={[
        { name: 'At risk', value: `${t.share}%`, note: `${r.currency} ${amount(t.late_balance)}` },
        { name: 'Late loans', value: String(t.late_loans), note: `Of ${some(t.loans, 'loan')}` },
        { name: 'Past due', value: amount(t.past), note: 'To collect now' },
        { name: 'Over 90 days', value: amount(worst.sums.late_balance), note: some(worst.sums.late_loans, 'loan') },
      ]} />
      <p className="soft">The whole balance of a loan is at risk as soon as one of its payments is late.</p>
      <div className="dashboard">
        <Card title="At risk by days late">
          <Bars items={groups.map((g) => ({
            name: <Button aria-pressed={days?.from === g.from} onClick={() => setDays(days?.from === g.from ? undefined : g)}>{daysLate(g.from, g.to)}</Button>,
            value: Number(g.sums.late_balance), text: `${amount(g.sums.late_balance)}, ${some(g.sums.late_loans, 'loan')}`,
          }))} />
        </Card>
        <Card title="At risk from month to month">
          <Bars items={r.months.map((m) => ({ name: m.until === r.day ? 'Today' : fullDay(m.until), value: Number(m.sums.share), text: `${m.sums.share}%` }))} />
          {r.months.length === 1 && <p className="soft">Earlier months show here once a month has ended.</p>}
        </Card>
      </div>
      {r.office_count > 1 && <Side label="Branches" of={r.offices} count={r.office_count} />}
      {!alone && r.office_count > 0 && <Side label="Loan officers" of={r.officers} count={r.officer_count} />}
      <h2>{days ? `Late loans, ${daysLate(days.from, days.to).toLowerCase()}` : 'Late loans'}</h2>
      {days && <div className="row"><Button onClick={() => setDays(undefined)}>Show all late loans</Button></div>}
      <Late key={days?.from} place={place} days={days} />
    </>
  );
}

const few = 10;
function Side({ label, of, count }: { label: string; of: Schemas['LoanRiskOf'][]; count: number }) {
  const [all, setAll] = useState(of.length <= few * 2);
  return (
    <>
      <h2>{label}</h2>
      <Table label={label} rows={all ? of : of.slice(0, few)} rowKey={(o) => o.of.id} columns={[
        { name: label === 'Branches' ? 'Branch' : 'Officer', cell: (o) => o.of.name },
        { name: 'Loans', right: true, cell: (o) => o.sums.loans },
        { name: 'Balance', right: true, cell: (o) => amount(o.sums.balance) },
        { name: 'Late loans', right: true, cell: (o) => o.sums.late_loans },
        { name: 'Past due', right: true, cell: (o) => amount(o.sums.past) },
        { name: 'At risk', right: true, cell: (o) => amount(o.sums.late_balance) },
        { name: 'Share', right: true, cell: (o) => `${o.sums.share}%` },
      ]} />
      {!all && <div className="row"><Button onClick={() => setAll(true)}>Show {of.length}</Button></div>}
      {count > of.length && <Note>These are the {of.length} with the most at risk of {count}. Choose an office to see the others.</Note>}
    </>
  );
}

function Late({ place, days }: { place: Place; days?: Days }) {
  // A loan whose late days do not count for a while is still late, so the first group has no lower end.
  const query = { ...place, late: true, days_from: days && days.from > 1 ? days.from : undefined, days_to: days?.to, limit: 25 };
  const key = JSON.stringify(query);
  const pages = usePages(key);
  const list = useLoad(`late ${key}${pages.cursor}`, (signal) => core.GET('/loans', { params: { query: { ...query, cursor: pages.cursor } }, signal }));
  return (
    <>
      <Table label="Late loans" rows={list.data?.items} rowKey={(l) => l.id} problem={list.problem?.text} empty="No loan is late here." columns={[
        { name: 'Loan', cell: (l) => <PortalLink href={placeOfLoan(l.id)}>{l.number}</PortalLink> },
        { name: 'Client', cell: (l) => <>{l.client.name}{l.group && <><br /><span className="soft">{l.group.name}</span></>}</> },
        { name: 'Officer', cell: (l) => l.officer.name },
        { name: 'Late', cell: (l) => <Chip tone={l.late_days > 30 ? 'bad' : 'wait'}>{some(l.late_days, 'day')}</Chip> },
        { name: 'Past due', right: true, cell: (l) => <strong>{amount(l.late)}</strong> },
        { name: 'Balance', right: true, cell: (l) => amount(l.balance) },
        { name: 'Office', cell: (l) => l.office.name },
      ]} />
      {list.data && <NewestFirst pages={pages} next={list.data.next} />}
    </>
  );
}
