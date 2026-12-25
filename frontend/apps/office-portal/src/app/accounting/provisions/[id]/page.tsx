import type { Metadata } from 'next';
import { OneMonth } from './one-month';

export const metadata: Metadata = { title: 'Provisions of a month' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  return <OneMonth id={(await params).id} />;
}
