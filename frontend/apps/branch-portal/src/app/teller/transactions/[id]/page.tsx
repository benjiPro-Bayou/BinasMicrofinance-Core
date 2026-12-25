import type { Metadata } from 'next';
import { Receipt } from '../../../../shared/counter/receipt';

export const metadata: Metadata = { title: 'Receipt' };
export default async function Page({ params, searchParams }: { params: Promise<{ id: string }>; searchParams: Promise<{ pay?: string }> }) {
  return <Receipt id={(await params).id} home={['Transactions', '/teller/transactions']} pay={(await searchParams).pay !== undefined} />;
}
