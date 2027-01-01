'use client';

import { ButtonLink, PageHead } from '@binas/ui-web';
import { useRights } from '@binas/staff-web/me';
import { PaymentList } from '@binas/staff-web/outside/list';
import { bankPaymentPage } from '../../../shared/counter/data';

export function Payments() {
  const { makes } = useRights();
  return (
    <>
      <PageHead title="To another bank">{makes('payments.payment.make') && <ButtonLink look="main" href="/teller/other-bank/send">Send money</ButtonLink>}</PageHead>
      <PaymentList page={bankPaymentPage} service="send" />
    </>
  );
}
