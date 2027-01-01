'use client';

import { ButtonLink, PageHead } from '@binas/ui-web';
import { useRights } from '@binas/staff-web/me';
import { PaymentList } from '@binas/staff-web/outside/list';
import { billPage } from '../../../shared/counter/data';

export function Bills() {
  const { makes } = useRights();
  return (
    <>
      <PageHead title="Bills">
        {makes('payments.cash.give') && <ButtonLink href="/teller/bills/give-back">Give cash back</ButtonLink>}
        {makes('payments.payment.make') && <ButtonLink href="/teller/bills/cash">Pay in cash</ButtonLink>}
        {makes('payments.payment.make') && <ButtonLink look="main" href="/teller/bills/pay">Pay a bill</ButtonLink>}
      </PageHead>
      <PaymentList page={billPage} service="bill" />
    </>
  );
}
