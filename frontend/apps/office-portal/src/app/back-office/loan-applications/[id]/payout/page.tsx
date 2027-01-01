import type { Metadata } from 'next';
import { PayoutPage } from '../../../../../shared/loans/payout';

export const metadata: Metadata = { title: 'Pay out' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return <PayoutPage key={id} id={id} />;
}
