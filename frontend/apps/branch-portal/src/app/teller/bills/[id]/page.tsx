import type { Metadata } from 'next';
import { One } from './one';

export const metadata: Metadata = { title: 'Paid bill' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  return <One id={(await params).id} />;
}
