import type { Metadata } from 'next';
import { OneDebt } from './one-debt';

export const metadata: Metadata = { title: 'Possible debt' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  return <OneDebt id={(await params).id} />;
}
