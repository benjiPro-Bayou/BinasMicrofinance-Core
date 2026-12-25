'use client';

import { Details, Card, Note, PageHead } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { amount, change, isNothing, plus } from '@binas/staff-web/amounts';
import { Loaded } from '@binas/staff-web/parts';
import { days, Part, Statements, StatementTabs, StillOpen, useAsked, useStatement } from '../statement';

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
          </>
        );
      }}</Loaded>}
    </>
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
