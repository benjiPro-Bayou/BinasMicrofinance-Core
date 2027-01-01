import type { Metadata } from 'next';
import Link from 'next/link';
import { PageHead } from '@binas/ui-web';
import { OneDispute } from '@binas/staff-web/outside/disputes';

export const metadata: Metadata = { title: 'Dispute with a partner' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return (
    <>
      <PageHead title="Dispute with a partner" crumb={<Link href="/accounting/partner-payments">Partner payments</Link>} />
      <OneDispute key={id} id={id} />
    </>
  );
}
