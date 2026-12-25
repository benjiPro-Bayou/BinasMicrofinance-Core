'use client';

import Link from 'next/link';
import { useState, type ReactNode } from 'react';
import { Card, Fields, FindField, Note, SelectField, Table, Tabs, TextField, type Choice, type Column } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { amount, change } from '@binas/staff-web/amounts';
import { findOffices, useLoad } from '@binas/staff-web/data';
import { accountName, CurrencyField, useCurrencies } from '@binas/staff-web/ledger';
import { useRights } from '@binas/staff-web/me';
import { fullDay, Loaded } from '@binas/staff-web/parts';
import { OneReport, useReports } from '@binas/staff-web/reports';
import { against, whole, type Against, type Period } from '../../shared/periods';

type Line = { account?: Schemas['LedgerAccountShort']; name?: string };

/** What a statement is about. All tabs of a page share it. */
export type Asked = {
  office?: Choice;
  currency: string;
  now: Period;
  before?: Period;
  /** Everything is chosen, so the core can be asked. */
  ready: boolean;
  /** Changes when something else is asked. */
  key: string;
  setOffice: (office?: Choice) => void;
  /** The part of an address that all statements share. */
  query: { below?: string; currency: string; from?: string; until: string; compare_from?: string; compare_until?: string };
  fields: ReactNode;
};

const useSystem = () => useLoad('system', (signal) => core.GET('/system', { signal }));

/** A page with statements. The days start with the month of the business date. */
export function Statements({ children }: { children: (date: string) => ReactNode }) {
  return <Loaded from={useSystem()}>{(system) => children(system.business_date)}</Loaded>;
}

export function useAsked(date: string, { days = 'period' }: { days?: 'period' | 'day' } = {}): Asked {
  const month = { from: `${date.slice(0, 8)}01`, until: date };
  const [office, setOffice] = useState<Choice>();
  const [chosen, setCurrency] = useState('');
  const [now, setNow] = useState<Period>(month);
  const [kind, setKind] = useState<Against>('nothing');
  const [own, setOwn] = useState<Period>(month);
  const currencies = useCurrencies();
  const currency = chosen || currencies.items[0]?.code || '';
  const before = against(kind, now, own);
  const period = days === 'period';
  const query = {
    below: office?.id, currency, from: period ? now.from : undefined, until: now.until,
    ...(before && { compare_from: period ? before.from : undefined, compare_until: before.until }),
  };
  const ready = !!currency && [now.until, ...(period ? [now.from] : []), ...(before ? [before.until, ...(period ? [before.from] : [])] : [])].every(whole);
  return {
    office, currency, now, before, ready, query, key: JSON.stringify(query), setOffice,
    fields: (
      <Card>
        <Fields>
          <FindField label="Office" placeholder="All offices of your role" value={office} onChange={setOffice} find={findOffices} hint="With all offices below it" />
          <CurrencyField of={currencies} value={currency} onChange={setCurrency} />
          {period && <TextField label="From" type="date" required value={now.from} onChange={(e) => setNow({ ...now, from: e.target.value })} />}
          <TextField label={period ? 'To' : 'On the day'} type="date" required value={now.until} onChange={(e) => setNow({ ...now, until: e.target.value })} />
          <SelectField label="Compare with" value={kind} onChange={(e) => setKind(e.target.value as Against)}
            options={[{ value: 'nothing', name: 'Nothing' }, { value: 'month', name: 'One month earlier' }, { value: 'year', name: 'One year earlier' }, { value: 'own', name: period ? 'Other days' : 'Another day' }]} />
          {kind === 'own' && period && <TextField label="Compared from" type="date" required value={own.from} onChange={(e) => setOwn({ ...own, from: e.target.value })} />}
          {kind === 'own' && <TextField label={period ? 'Compared to' : 'Compared day'} type="date" required value={own.until} onChange={(e) => setOwn({ ...own, until: e.target.value })} />}
        </Fields>
      </Card>
    ),
  };
}

/** Reads a statement again when something else is asked. */
export function useStatement<T>(name: string, asked: Asked, read: (signal: AbortSignal) => Promise<{ data?: T; error?: unknown }>) {
  return useLoad<T>(`${name} ${asked.ready} ${asked.key}`, async (signal) => (asked.ready ? read(signal) : {}));
}

/** Figures of days that can still change. */
export function StillOpen({ of, until }: { of: Schemas['LedgerOpenOffices']; until: string }) {
  const { sees } = useRights();
  if (of.count === 0) return <Note tone="good">The books of these offices are closed until {fullDay(until)}, so these figures stay as they are.</Note>;
  const names = `${of.names.join(', ')}${of.count > of.names.length ? ` and ${amount(String(of.count - of.names.length))} more` : ''}`;
  return (
    <Note tone="wait">
      These figures can still change. {of.count === 1 ? 'One office is' : `${amount(String(of.count))} offices are`} not closed until {fullDay(until)}: {names}.
      {sees('ledger.closing.view') && <> <Link href={`/accounting/closures?before=${until}`}>Look at the closures</Link></>}
    </Note>
  );
}

export const days = (p: Period, day?: boolean) => (day ? fullDay(p.until) : `${fullDay(p.from)} to ${fullDay(p.until)}`);

/** The account with its entries behind it, or a line that is no account. */
export function NameOf({ of }: { of: Line }) {
  const { sees } = useRights();
  if (!of.account) return <>{of.name}</>;
  return sees('ledger.account.view') ? <Link href={`/accounting/chart-of-accounts/${of.account.id}`}>{accountName(of.account)}</Link> : <>{accountName(of.account)}</>;
}

/** The figure, and beside it the one of the other time and what changed. */
export function compared<Row extends { before?: string }>(asked: Asked, name: string, value: (row: Row) => string, day?: boolean): Column<Row>[] {
  return [
    { name, right: true, cell: (r) => amount(value(r)) },
    ...(asked.before ? [
      { name: days(asked.before, day), right: true, cell: (r: Row) => amount(r.before ?? '') },
      { name: 'Change', right: true, cell: (r: Row) => (r.before === undefined ? '' : change(value(r), r.before)) },
    ] : []),
  ];
}
/** The total under such columns. */
export const totals = (asked: Asked, value: string, before?: string) => [amount(value), ...(asked.before ? [amount(before ?? ''), before === undefined ? '' : change(value, before)] : [])];

/** One part of a statement with its accounts and its total. */
export function Part({ asked, name, of, day }: { asked: Asked; name: string; of: Schemas['LedgerStatementPart']; day?: boolean }) {
  return (
    <section className="stack" aria-label={name}>
      <h2>{name}</h2>
      <Table label={name} rows={of.lines.map((l, n) => ({ ...l, n }))} rowKey={(l) => String(l.n)} empty="Nothing stands here."
        columns={[{ name: 'Account', cell: (l) => <NameOf of={l} /> }, ...compared<Schemas['LedgerStatementLine'] & { n: number }>(asked, days(asked.now, day), (l) => l.amount, day)]}
        total={[`Total ${name.toLowerCase()}`, ...totals(asked, of.total, of.before)]} />
    </section>
  );
}

/** The tabs that a role may open. The report with the same name makes the files. */
export function StatementTabs({ label, tabs, open, onOpen }: { label: string; tabs: { name: string; content: ReactNode }[]; open?: number; onOpen?: (at: number) => void }) {
  const { sees } = useRights();
  const all = [...(sees('ledger.statement.view') ? tabs : []), ...(sees('reports.report.view') ? [{ name: 'Files and printing', content: <Files name={label} /> }] : [])];
  return <Tabs label={`Views of the ${label.toLowerCase()}`} items={all} open={open} onOpen={onOpen} />;
}

function Files({ name }: { name: string }) {
  return (
    <Loaded from={useReports()}>{(list) => {
      const report = list.items.find((r) => r.name.toLowerCase() === name.toLowerCase());
      return report ? <OneReport report={report} date={list.business_date} currency={list.base_currency} /> : <Note>No report of your role has the name {name}. An administrator can add it under Administration, Reports.</Note>;
    }}</Loaded>
  );
}
