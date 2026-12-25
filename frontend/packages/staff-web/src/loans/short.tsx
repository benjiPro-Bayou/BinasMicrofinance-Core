'use client';

import { Card, Details, Note } from '@binas/ui-web';
import { amount } from '../amounts';
import { core } from '../core';
import { useLoad } from '../data';
import { fullDay, Loaded } from '../parts';
import { PortalLink } from '../portal';
import { Checks, Debt, Loans } from './parts';

/** What somebody who decides about a loan wants to see: who asks for how much, the checks, and what is left each month. */
export function LoanInShort({ id }: { id: string }) {
  const one = useLoad(`loan ${id}`, (signal) => core.GET('/loan-applications/{id}', { params: { path: { id } }, signal }));
  return (
    <Loaded from={one}>{(a) => {
      const { application: h } = a;
      const alone = a.members.length === 1 ? a.members[0] : undefined;
      return (
        <>
          <Card title="The loan" right={<PortalLink href={`/back-office/loan-applications/${id}`}>The whole application</PortalLink>}>
            <Details items={[
              ['Client', h.client.name], ['Product', h.product.name], ['Asked for', `${h.currency} ${amount(h.amount)}`], ['Loan officer', h.officer.name], ['Asked on', fullDay(h.asked_on)], ['Paid out on', fullDay(a.details.payout_on)],
              ['Guarantors', a.guarantors.length ? a.guarantors.map((g) => g.client.name).join(', ') : 'None'], ['Security', a.security.length ? a.security.map((s) => s.name).join(', ') : 'None'],
            ]} />
          </Card>
          {a.problem && <Note tone="bad">The payments cannot be worked out now: {a.problem}.</Note>}
          {a.checks.length > 0 && <Checks of={a.checks} />}
          <Loans of={a.members} currency={h.currency} />
          {alone?.debt && <Card title="Income and debt, each month"><Debt of={alone.debt} /></Card>}
        </>
      );
    }}</Loaded>
  );
}
