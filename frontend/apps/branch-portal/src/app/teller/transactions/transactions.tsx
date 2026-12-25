'use client';

import Link from 'next/link';
import { Figures, PageHead } from '@binas/ui-web';
import { money } from '@binas/staff-web/amounts';
import { useMyDrawer } from '../../../shared/cash/data';
import { WithDrawer } from '../../../shared/cash/drawer';
import { receiptPage } from '../../../shared/counter/data';
import { PaymentList } from '../../../shared/counter/list';

export function Transactions() {
  const mine = useMyDrawer();
  return (
    <>
      <PageHead title="Transactions" />
      <WithDrawer from={mine}>{(turn) => (
        <>
          {turn.cash.map((c) => <Figures key={c.currency} items={[
            { name: `In today, ${c.currency}`, value: money({ ...c, amount: c.in }) }, { name: `Out today, ${c.currency}`, value: money({ ...c, amount: c.out }) }, { name: 'Now in the drawer', value: money(c), href: '/teller/cash-count' },
          ]} />)}
          <PaymentList label="My transactions" day={turn.date} page={receiptPage} />
        </>
      )}</WithDrawer>
      <p className="soft">Only your own payments show here. A receipt number is given only after the approval. Requests that still wait are in <Link href="/teller/to-check">My requests</Link>.</p>
    </>
  );
}
