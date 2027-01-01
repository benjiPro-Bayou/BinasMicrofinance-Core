'use client';

import Link from 'next/link';
import { Card, Details, PageHead } from '@binas/ui-web';
import { isNothing, money } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { useLoad } from '@binas/staff-web/data';
import { ArrivalList } from '@binas/staff-web/outside/came';
import { PaymentList } from '@binas/staff-web/outside/list';
import { pages } from '@binas/staff-web/outside/words';
import { fullTime, Loaded } from '@binas/staff-web/parts';
import { home } from '../../partner-settlement';

export function Made({ id }: { id: string }) {
  const one = useLoad(`partner settlement ${id}`, (signal) => core.GET('/partner-settlements/{id}', { params: { path: { id } }, signal }));
  return (
    <Loaded from={one}>{(s) => {
      const sum = (amount: string) => money({ currency: s.currency, amount });
      return (
        <>
          <PageHead title={`Settlement ${s.reference}`} crumb={<Link href={`${home}/${s.partner.id}`}>{s.partner.name}</Link>} />
          <Card title={isNothing(s.net) ? 'Nothing had to move' : `${s.we_pay ? 'We paid' : 'The partner paid'} ${sum(s.moved)}`}>
            <Details items={[
              ['Payments of our clients', sum(s.paid)], ['Given back by the partner', sum(s.given_back)], ['Money that came', sum(s.came)], ['Sent back to its sender', sum(s.sent_back)], ...(isNothing(s.commission) ? [] : [['Our commission, kept', sum(s.commission)] as [string, string]]), ['Together', sum(s.net)],
              ...(isNothing(s.differs) ? [] : [['On the account for differences', sum(s.differs)] as [string, string]]),
              ['Until', fullTime(s.until)], ['Written down', `${fullTime(s.at)}, ${s.by}`], ...(s.note ? [['Note', s.note] as [string, string]] : []), ['Entry', <Link key="e" href={`/accounting/entries/${s.entry}`}>See the entry</Link>],
            ]} />
          </Card>
          <h2>Money that went out</h2>
          <PaymentList settlement={id} page={pages.payment} />
          <h2>Money that came in</h2>
          <ArrivalList settlement={id} />
        </>
      );
    }}</Loaded>
  );
}
