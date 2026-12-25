import type { Metadata } from 'next';
import { FactsPage } from '../../../../../../shared/loans/facts';

export const metadata: Metadata = { title: 'Loan facts' };
export default async function Page({ params }: { params: Promise<{ id: string; client: string }> }) {
  const { id, client } = await params;
  return <FactsPage key={client} id={id} client={client} />;
}
