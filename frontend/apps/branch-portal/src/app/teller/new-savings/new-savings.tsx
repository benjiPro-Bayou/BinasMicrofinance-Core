'use client';

import { useRouter } from 'next/navigation';
import { useState } from 'react';
import { PageHead } from '@binas/ui-web';
import { NewAccount } from '@binas/staff-web/accounts/new';
import { useMyDrawer } from '../../../shared/cash/data';
import { WithDrawer } from '../../../shared/cash/drawer';
import { Waiting } from '../../../shared/counter/after';
import { receiptPage } from '../../../shared/counter/data';

/** The same form as in the back office, and the first deposit with it. */
export function NewSavings() {
  const router = useRouter();
  const mine = useMyDrawer();
  const [round, setRound] = useState(0);
  return (
    <>
      {mine.data && !mine.data.turn && <PageHead title="New savings account" />}
      <WithDrawer from={mine}>{() => (
        <NewAccount key={round} kind="savings" counter={{
          right: 'counter.opening.make', home: ['My drawer', '/teller'],
          waiting: (sent, back) => <Waiting sent={sent} way="in" back={back} next={() => setRound((n) => n + 1)} />,
          done: (d) => router.push(receiptPage(d.id)),
        }} />
      )}</WithDrawer>
    </>
  );
}
