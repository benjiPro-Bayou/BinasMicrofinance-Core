'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, Chip, Details, Table } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount } from '@binas/staff-web/amounts';
import { placeOfClient } from '@binas/staff-web/clients/find';
import { fullDay } from '@binas/staff-web/parts';
import { bySeverity, checkNames, read, results } from './words';

type Member = Schemas['LoanMember'];
export const zero = (text: string) => /^0(\.0+)?$/.test(text);

/** What speaks for and against an application. What is fine is only counted first. */
export function Checks({ of }: { of: Schemas['LoanCheck'][] }) {
  const [all, setAll] = useState(false);
  const fine = of.filter((c) => c.result === 'fine').length;
  const button = fine > 0 && <Button aria-expanded={all} onClick={() => setAll(!all)}>{all ? 'Hide what is fine' : fine === 1 ? 'Show 1 check that is fine' : `Show ${fine} checks that are fine`}</Button>;
  return (
    <>
      <Results of={bySeverity(of).filter((c) => all || c.result !== 'fine')} />
      {button && <div className="row">{button}</div>}
    </>
  );
}

function Results({ of }: { of: Schemas['LoanCheck'][] }) {
  return (
    <Table label="Checks" rows={of.map((c, n) => ({ ...c, key: String(n) }))} rowKey={(c) => c.key} empty="Nothing is in the way." columns={[
      { name: 'Check', cell: (c) => checkNames[c.what] },
      { name: 'Result', cell: (c) => <Chip tone={results[c.result][1]}>{results[c.result][0]}</Chip> },
      { name: 'Who', cell: (c) => c.client?.name ?? 'The whole application' },
      { name: 'Why', cell: (c) => read(c.says) },
    ]} />
  );
}

/** All loans of the application, one line for each borrower. */
export function Loans({ of, currency, more }: { of: Member[]; currency: string; more?: (m: Member) => React.ReactNode }) {
  const each = (m: Member) => m.terms.installments.find((i) => i.number > 0);
  return (
    <Table label="Loans" rows={of} rowKey={(m) => m.client.id} columns={[
      { name: 'Client', cell: (m) => <Link href={placeOfClient({ kind: 'person', id: m.client.id })}>{m.client.name}</Link> },
      { name: `Asked for, ${currency}`, right: true, cell: (m) => amount(m.asked) },
      ...(of.some((m) => m.approved) ? [{ name: 'Approved', right: true, cell: (m: Member) => m.approved && <strong>{amount(m.approved)}</strong> }] : []),
      { name: 'Each payment', right: true, cell: (m) => each(m) && amount(each(m)!.payment) },
      { name: 'Payments', right: true, cell: (m) => m.terms.installments.length || '' },
      { name: 'Total cost', right: true, cell: (m) => m.terms.cost && amount(m.terms.cost) },
      { name: 'Debt of the income', right: true, cell: (m) => (m.debt?.share ? `${m.debt.share}%${m.debt.most ? ` of ${m.debt.most}%` : ''}` : 'Not known') },
      ...(of.some((m) => m.purpose) ? [{ name: 'Purpose', cell: (m: Member) => m.purpose }] : []),
      ...(more ? [{ name: 'Answer of the client', cell: more }] : []),
    ]} />
  );
}

/** Income against debt, for one borrower. */
export function Debt({ of: d }: { of: Schemas['LoanDebt'] }) {
  return (
    <Details items={[
      ['Income a month', amount(d.income)], ['Expenses', amount(d.expenses)], ['Loans at others', amount(d.others)], ['Other loans here', amount(d.here)], ['This loan', amount(d.this_loan)],
      ['All loans of the income', <strong key="share">{d.share ? `${d.share}%` : 'Not known'}{d.most && `, at most ${d.most}%`}</strong>], ['Left each month', amount(d.left)],
    ]} />
  );
}

export function Schedule({ of: l, label = 'Payments', names }: { of: Schemas['LoanAnswer']; label?: string; names?: Record<string, string> }) {
  const more = l.installments.some((i) => !zero(i.fees) || !zero(i.tax));
  const name = (key: string, english: string) => names?.[key] ?? english;
  type Line = (typeof l.installments)[number];
  return (
    <Table label={label} rows={l.installments} rowKey={(i) => String(i.number)} columns={[
      { name: name('date', 'Due'), cell: (i) => fullDay(i.due) },
      { name: name('principal', 'Principal'), right: true, cell: (i) => amount(i.principal) },
      { name: name('interest_part', 'Interest'), right: true, cell: (i) => amount(i.interest) },
      ...(more ? [{ name: name('fees', 'Fees and taxes'), right: true, cell: (i: Line) => [i.fees, i.tax].filter((t) => !zero(t)).map(amount).join(' + ') || amount(i.fees) }] : []),
      { name: name('payment_part', 'Payment'), right: true, cell: (i) => amount(i.payment) },
      { name: name('left', 'Left'), right: true, cell: (i) => amount(i.left) },
    ]} />
  );
}
