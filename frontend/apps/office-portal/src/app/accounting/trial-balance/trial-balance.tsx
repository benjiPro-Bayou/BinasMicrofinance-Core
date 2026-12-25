'use client';

import { PageHead, Table } from '@binas/ui-web';
import { core } from '@binas/staff-web/core';
import { amount, isNothing } from '@binas/staff-web/amounts';
import { Loaded } from '@binas/staff-web/parts';
import { days, NameOf, Statements, StatementTabs, StillOpen, useAsked, useStatement } from '../statement';

const quiet = (text?: string) => (text === undefined || isNothing(text) ? '' : amount(text));

export function TrialBalance() {
  return (
    <>
      <PageHead title="Trial balance" crumb="Reports" />
      <Statements>{(date) => <StatementTabs label="Trial balance" tabs={[{ name: 'Trial balance', content: <Balance date={date} /> }]} />}</Statements>
    </>
  );
}

function Balance({ date }: { date: string }) {
  const asked = useAsked(date);
  const got = useStatement('trial', asked, (signal) => core.GET('/ledger/trial-balance', { params: { query: asked.query }, signal }));
  return (
    <>
      {asked.fields}
      {asked.ready && <Loaded from={got}>{({ lines, total, open }) => (
        <>
          <StillOpen of={open} until={asked.now.until} />
          <Table label="Trial balance" rows={lines} rowKey={(l) => l.account.id} empty="Nothing was booked until this day." columns={[
            { name: 'Account', cell: (l) => <NameOf of={l} /> },
            { name: 'At the start', right: true, cell: (l) => quiet(l.start) },
            { name: 'Debit', right: true, cell: (l) => quiet(l.debit) },
            { name: 'Credit', right: true, cell: (l) => quiet(l.credit) },
            { name: 'Debit at the end', right: true, cell: (l) => quiet(l.end_debit) },
            { name: 'Credit at the end', right: true, cell: (l) => quiet(l.end_credit) },
            ...(asked.before ? [
              { name: 'Debit before', right: true, cell: (l: (typeof lines)[number]) => quiet(l.before_debit) },
              { name: 'Credit before', right: true, cell: (l: (typeof lines)[number]) => quiet(l.before_credit) },
            ] : []),
          ]} total={['Total', ...[total.start, total.debit, total.credit, total.end_debit, total.end_credit, ...(asked.before ? [total.before_debit ?? '', total.before_credit ?? ''] : [])].map(amount)]} />
          <p className="soft">{days(asked.now)}. At the start is debit less credit, so an amount below zero stands on the credit side.{asked.before && ` Before means at the end of ${days(asked.before)}.`}</p>
        </>
      )}</Loaded>}
    </>
  );
}
