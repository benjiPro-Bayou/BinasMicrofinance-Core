'use client';

import { useState } from 'react';
import { Note, PageHead, Pills, SearchBox, Tools } from '@binas/ui-web';
import { useCalm } from '@binas/staff-web/data';
import { ArrivalList } from '@binas/staff-web/outside/came';
import { PaymentList } from '@binas/staff-web/outside/list';

export function PartnerPayments() {
  const [way, setWay] = useState<'out' | 'in'>('out');
  const [text, setText] = useState('');
  const reference = useCalm(text.trim());
  return (
    <>
      <PageHead title="Partner payments" crumb="Settlement" />
      <Pills label="Direction" value={way} onChange={setWay} options={[{ value: 'out', name: 'Money that goes out' }, { value: 'in', name: 'Money that came in' }]} />
      <Note>{way === 'out' ? 'Payments of clients to other banks and wallets. Money without a clear answer stays on hold until the partner says what happened.' : 'Money from other banks and wallets that is in the accounts of our clients.'}</Note>
      <Tools><SearchBox label="Our reference or that of the partner" value={text} onChange={setText} /></Tools>
      {way === 'out' ? <PaymentList page={(id) => `/accounting/partner-payments/${id}`} reference={reference} /> : <ArrivalList reference={reference} />}
    </>
  );
}
