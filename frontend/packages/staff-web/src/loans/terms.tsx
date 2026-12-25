'use client';

import { Card, Details, Note, Table } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount, change } from '../amounts';
import { core } from '../core';
import { useLoad } from '../data';
import { fullDay, Loaded } from '../parts';
import { PortalLink } from '../portal';
import { zero } from './parts';
import { placeOfLoan, read } from './words';

type Figures = Schemas['LoanPlanFigures'];

/** What new terms do to a loan: the plan of now and the new one side by side, and what it costs the client. */
export function Compared({ now, then, moved, plan }: { now: Figures; then: Figures; moved?: string; plan: Schemas['LoanSchedulePayment'][] }) {
  const extra = change(then.open, now.open);
  const rows: { name: string; cell: (f: Figures) => string }[] = [
    { name: 'Payments', cell: (f) => String(f.payments) }, { name: 'Next payment', cell: (f) => (f.next_on ? `${amount(f.next_amount ?? '0')} on ${fullDay(f.next_on)}` : '') }, { name: 'Last payment', cell: (f) => (f.last_on ? fullDay(f.last_on) : '') },
    { name: 'Interest of the whole loan', cell: (f) => amount(f.interest) }, { name: 'Still to pay', cell: (f) => amount(f.open) },
  ];
  return (
    <section aria-label="What the new terms do" className="stack">
      <Table label="Now and then" rows={rows} rowKey={(r) => r.name} columns={[{ name: '', cell: (r) => r.name }, { name: 'Now', right: true, cell: (r) => r.cell(now) }, { name: 'New', right: true, cell: (r) => <strong>{r.cell(then)}</strong> }]} />
      <Details items={[
        ['Costs the client', extra.startsWith('-') ? `${extra.slice(1)} less than now` : zero(extra) ? 'The same as now' : `${extra} more than now`],
        ...(moved && !zero(moved) ? [['Due until now, goes into the new plan', amount(moved)] as [string, string]] : []),
      ]} />
      <details>
        <summary>All new payments</summary>
        <Table label="New payments" rows={plan} rowKey={(p) => String(p.number)} columns={[{ name: 'Due', cell: (p) => fullDay(p.due) }, { name: 'Principal', right: true, cell: (p) => amount(p.amounts.principal) }, { name: 'Interest', right: true, cell: (p) => amount(p.amounts.interest) }, { name: 'Payment', right: true, cell: (p) => amount(p.open) }]} />
      </details>
    </section>
  );
}

/** For somebody who decides about new terms. They are worked out again as the loan stands now. */
export function TermsInShort({ id, asked }: { id: string; asked: Record<string, unknown> }) {
  const { count, first_on, rate, every, grace, everything } = asked as Schemas['LoanTermsInput'];
  const then = useLoad(`terms of ${id} ${JSON.stringify(asked)}`, (signal) => core.GET('/loans/{id}/terms', { params: { path: { id }, query: { count, first_on, rate, every, grace, everything } }, signal }));
  return (
    <Card title="The loan before and after" right={<PortalLink href={placeOfLoan(id)}>The whole loan</PortalLink>}>
      <Loaded from={then}>{(t) => (t.problem || !t.then ? <Note tone="bad">{read(t.problem ?? 'These terms are not possible')}.</Note> : <Compared now={t.now} then={t.then} moved={t.moved} plan={t.plan} />)}</Loaded>
    </Card>
  );
}
