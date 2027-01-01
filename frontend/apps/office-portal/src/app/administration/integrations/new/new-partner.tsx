'use client';

import Link from 'next/link';
import { PageHead } from '@binas/ui-web';
import { useGo } from '@binas/staff-web/portal';
import { PartnerForm } from '../partner-form';
import { home } from '../words';

export function NewPartner() {
  const go = useGo();
  return (
    <>
      <PageHead title="Add a partner" crumb={<Link href={home}>Partner integrations</Link>} />
      <PartnerForm done={(id) => go(`${home}/${id}`)} />
    </>
  );
}
