'use client';

import Link from 'next/link';
import { Printer } from 'lucide-react';
import { Button, ButtonLink, PageHead } from '@binas/ui-web';
import { useRights } from '@binas/staff-web/me';
import { PaymentReceipt, PaymentStory, usePayment } from '@binas/staff-web/outside/one';
import { Loaded } from '@binas/staff-web/parts';

export function One({ id }: { id: string }) {
  const one = usePayment(id);
  const { makes } = useRights();
  return (
    <>
      <PageHead title="Payment to another bank" crumb={<Link href="/teller/other-bank">To another bank</Link>}>
        <Button icon={Printer} onClick={() => print()}>Print receipt</Button>
        {makes('payments.payment.make') && <ButtonLink look="main" href="/teller">Next client</ButtonLink>}
      </PageHead>
      <Loaded from={one}>{(p) => <div className="receipt"><PaymentReceipt of={p} /><PaymentStory of={p} again={one.again} /></div>}</Loaded>
    </>
  );
}
