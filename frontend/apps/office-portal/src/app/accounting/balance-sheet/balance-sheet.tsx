'use client';

import { Details, Card, Note, PageHead, Table } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import Link from 'next/link';
import { core } from '@binas/staff-web/core';
import { amount, change, isNothing, plus } from '@binas/staff-web/amounts';
import { useRights } from '@binas/staff-web/me';
import { Loaded } from '@binas/staff-web/parts';
import { compared, days, Part, Statements, StatementTabs, StillOpen, useAsked, totals, useStatement, type Asked } from '../statement';

type Name = Schemas['LedgerStatementPart']['part'];
const names: Partial<Record<Name, string>> = { assets: 'Assets', liabilities: 'Liabilities', equity: 'Equity', operating: 'Daily work', investing: 'Things bought to keep', financing: 'Own capital and borrowing' };
const totalOf = (s: Schemas['LedgerStatement'], part: Name) => s.parts.find((p) => p.part === part);

export function BalanceSheet() {
  return (
    <>
      <PageHead title="Balance sheet" crumb="Reports" />
      <Statements>{(date) => <StatementTabs label="Balance sheet" tabs={[{ name: 'Balance sheet', content: <Sheet date={date} /> }, { name: 'Cash flow', content: <CashFlow date={date} /> }]} />}</Statements>
    </>
  );
}

function Sheet({ date }: { date: string }) {
  const { sees } = useRights();
  const asked = useAsked(date, { days: 'day' });
  const got = useStatement('balance', asked, (signal) => core.GET('/ledger/statement', { params: { query: { ...asked.query, kind: 'balance' } }, signal }));
  return (
    <>
      {asked.fields}
      {asked.ready && <Loaded from={got}>{(s) => {
        const assets = totalOf(s, 'assets')?.total ?? '0';
        const other = plus(totalOf(s, 'liabilities')?.total ?? '0', totalOf(s, 'equity')?.total ?? '0');
        const off = change(assets, other.replaceAll(',', ''));
        return (
          <>
            <StillOpen of={s.open} until={asked.now.until} />
            {!isNothing(off) && <Note tone="bad">Assets are not equal to liabilities and equity. The difference is {asked.currency} {off}.</Note>}
            {s.parts.map((p) => <Part key={p.part} asked={asked} name={names[p.part] ?? p.part} of={p} day />)}
            <Card><Details items={[['Assets', `${asked.currency} ${amount(assets)}`], ['Liabilities and equity', `${asked.currency} ${other}`]]} /></Card>
            {sees('possible.debt.view') && <OutsideIt asked={asked} />}
          </>
        );
      }}</Loaded>}
    </>
  );
}

type Sum = Schemas['PossibleDebtSum'];
const kinds: Record<Sum['kind'], string> = { guarantee: 'Guarantees', letter_of_credit: 'Letters of credit', credit_line: 'Unused credit lines', loan_parts: 'Parts of loans that are not paid out yet' };

/** What may become a debt one day. It is not part of the sums above. */
function OutsideIt({ asked }: { asked: Asked }) {
  const { below, currency, until, compare_until } = asked.query;
  const got = useStatement('possible debts', asked, (signal) => core.GET('/possible-debts/sums', { params: { query: { below, currency, until, compare_until } }, signal }));
  return (
    <section className="stack" aria-label="Outside the balance sheet">
      <h2>Outside the balance sheet</h2>
      <p className="soft">These may become debts of clients one day. They are not part of the sums above. <Link href="/accounting/possible-debts">Look at the guarantees and credit lines</Link></p>
      <Loaded from={got}>{(s) => (
        <Table label="Outside the balance sheet" rows={s.items} rowKey={(x) => x.kind} columns={[
          { name: 'Kind', cell: (x) => kinds[x.kind] },
          { name: 'How many', right: true, cell: (x) => amount(String(x.count)) },
          { name: 'Security', right: true, cell: (x) => x.security && amount(x.security) },
          ...compared<Sum>(asked, days(asked.now, true), (x) => x.amount, true),
        ]} total={['Total', '', '', ...totals(asked, s.total, s.before)]} />
      )}</Loaded>
    </section>
  );
}

function CashFlow({ date }: { date: string }) {
  const asked = useAsked(date);
  const got = useStatement('cash flow', asked, (signal) => core.GET('/ledger/statement', { params: { query: { ...asked.query, kind: 'cash_flow' } }, signal }));
  return (
    <>
      {asked.fields}
      {asked.ready && <Loaded from={got}>{(s) => {
        const [start, end] = [totalOf(s, 'start'), totalOf(s, 'end')];
        const row = (p?: Schemas['LedgerStatementPart']) => `${asked.currency} ${amount(p?.total ?? '0')}${p?.before === undefined ? '' : `, before ${amount(p.before)}`}`;
        return (
          <>
            <StillOpen of={s.open} until={asked.now.until} />
            <Card><Details items={[['Cash at the start', row(start)], ['Cash at the end', row(end)], ['Days', days(asked.now)]]} /></Card>
            {s.parts.filter((p) => names[p.part]).map((p) => <Part key={p.part} asked={asked} name={names[p.part]!} of={p} />)}
            <p className="soft">An amount below zero is cash that went out. In which part an account stands is chosen in the chart of accounts.</p>
          </>
        );
      }}</Loaded>}
    </>
  );
}
