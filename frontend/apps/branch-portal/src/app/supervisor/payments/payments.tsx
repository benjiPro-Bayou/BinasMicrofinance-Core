'use client';

import { PageHead } from '@binas/ui-web';
import { Loaded } from '@binas/staff-web/parts';
import { useOffice } from '../../../shared/cash/data';
import { OfficeTools } from '../../../shared/cash/lists';
import { useVault } from '../../../shared/cash/vault-now';
import { PaymentList } from '../../../shared/counter/list';

/** What all tellers of an office took and paid. */
export function Payments() {
  const { office, choose } = useOffice();
  const vault = useVault(office?.id);
  return (
    <>
      <PageHead title="Payments" crumb={office?.name} />
      <OfficeTools office={office} choose={choose} />
      <Loaded from={vault}>{(v) => <PaymentList key={v.office.id} label="Payments of the tellers" office={v.office.id} day={v.date} page={(id) => `/supervisor/payments/${id}`} />}</Loaded>
    </>
  );
}
