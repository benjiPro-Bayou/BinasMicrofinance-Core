'use client';

import type { ReactNode } from 'react';
import { Card, Details, PageHead, Table } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { amount, isNothing } from '@binas/staff-web/amounts';
import { Loaded } from '@binas/staff-web/parts';
import { compared, days, Part, Statements, StatementTabs, StillOpen, totals, useAsked, useStatement, type Asked } from '../statement';

export function IncomeStatement() {
  return (
    <>
      <PageHead title="Income statement" crumb="Reports" />
      <Statements>{(date) => <Income date={date} />}</Statements>
    </>
  );
}

function Income({ date }: { date: string }) {
  const asked = useAsked(date);
  const tab = (content: ReactNode) => <>{asked.fields}{asked.ready && content}</>;
  return <StatementTabs label="Income statement" tabs={[{ name: 'By account', content: tab(<ByAccount asked={asked} />) }, { name: 'By branch', content: tab(<ByBranch asked={asked} />) }]} />;
}

const result = (asked: Asked, value: string, before?: string) => `${asked.currency} ${amount(value)}${before === undefined ? '' : `, before ${amount(before)}`}`;

function ByAccount({ asked }: { asked: Asked }) {
  const got = useStatement('income', asked, (signal) => core.GET('/ledger/statement', { params: { query: { ...asked.query, kind: 'income' } }, signal }));
  return (
    <Loaded from={got}>{(s) => (
      <>
        <StillOpen of={s.open} until={asked.now.until} />
        {s.parts.map((p) => <Part key={p.part} asked={asked} name={p.part === 'income' ? 'Income' : 'Expense'} of={p} />)}
        <Card><Details items={[[s.result.startsWith('-') ? 'Loss' : 'Profit', result(asked, s.result, s.result_before)], ['Days', days(asked.now)]]} /></Card>
      </>
    )}</Loaded>
  );
}

function ByBranch({ asked }: { asked: Asked }) {
  const got = useStatement('results', asked, (signal) => core.GET('/ledger/results', { params: { query: asked.query }, signal }));
  return (
    <Loaded from={got}>{({ items, total, open }) => (
      <>
        <StillOpen of={open} until={asked.now.until} />
        <Table label="Result by branch" rows={items.filter((r) => ![r.income, r.expense, r.before ?? ''].every(isNothing))} rowKey={(r) => r.office?.id ?? ''} empty="No office earned or spent anything in these days." columns={[
          { name: 'Office', cell: (r) => <OfficeOf of={r} asked={asked} /> },
          { name: 'Income', right: true, cell: (r) => amount(r.income) },
          { name: 'Expense', right: true, cell: (r) => amount(r.expense) },
          ...compared<Schemas['LedgerResult']>(asked, 'Result', (r) => r.result),
        ]} total={['Total', amount(total.income), amount(total.expense), ...totals(asked, total.result, total.before)]} />
      </>
    )}</Loaded>
  );
}

/** An office with others below it opens into them. */
export function OfficeOf({ of: { office, below = 0 }, asked }: { of: { office?: Schemas['Named']; below?: number }; asked: Pick<Asked, 'setOffice'> }) {
  if (!office) return null;
  return below > 0 ? <><button type="button" className="text-button" onClick={() => asked.setOffice(office)}>{office.name}</button> <span className="soft">with {below} below</span></> : <>{office.name}</>;
}
