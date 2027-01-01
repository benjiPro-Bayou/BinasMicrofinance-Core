import type { Metadata } from 'next';
import { OnePayment } from './one-payment';

export const metadata: Metadata = { title: 'Partner payment' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return <OnePayment key={id} id={id} />;
}
