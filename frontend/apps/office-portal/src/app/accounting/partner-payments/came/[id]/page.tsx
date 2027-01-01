import type { Metadata } from 'next';
import Link from 'next/link';
import { PageHead } from '@binas/ui-web';
import { OneArrival } from '@binas/staff-web/outside/came';

export const metadata: Metadata = { title: 'Money that came in' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return (
    <>
      <PageHead title="Money that came in" crumb={<Link href="/accounting/partner-payments">Partner payments</Link>} />
      <OneArrival key={id} id={id} />
    </>
  );
}
