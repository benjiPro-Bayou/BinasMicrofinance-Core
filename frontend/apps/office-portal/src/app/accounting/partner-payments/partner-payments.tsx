'use client';

import { useState } from 'react';
import { Note, PageHead, SearchBox, Tools } from '@binas/ui-web';
import { useCalm } from '@binas/staff-web/data';
import { PaymentList } from '@binas/staff-web/outside/list';

export function PartnerPayments() {
  const [text, setText] = useState('');
  const reference = useCalm(text.trim());
  return (
    <>
      <PageHead title="Partner payments" crumb="Settlement" />
      <Note>Payments of clients to other banks and wallets. Money without a clear answer stays on hold until the partner says what happened.</Note>
      <Tools><SearchBox label="Our reference or that of the partner" value={text} onChange={setText} /></Tools>
      <PaymentList page={(id) => `/accounting/partner-payments/${id}`} reference={reference} />
    </>
  );
}
