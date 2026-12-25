import type { Metadata } from 'next';
import { Receipt } from '../../../../shared/counter/receipt';

export const metadata: Metadata = { title: 'Receipt' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  return <Receipt id={(await params).id} home={['Payments', '/supervisor/payments']} />;
}
