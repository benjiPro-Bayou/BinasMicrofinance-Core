'use client';

import Link from 'next/link';
import { PageHead } from '@binas/ui-web';
import { Loaded } from '@binas/staff-web/parts';
import { PaymentReceipt, PaymentStory, usePayment } from '@binas/staff-web/outside/one';

export function OnePayment({ id }: { id: string }) {
  const one = usePayment(id);
  return (
    <>
      <PageHead title="Partner payment" crumb={<Link href="/accounting/partner-payments">Partner payments</Link>} />
      <Loaded from={one}>{(p) => <div className="home"><PaymentReceipt of={p} /><PaymentStory of={p} again={one.again} /></div>}</Loaded>
    </>
  );
}
