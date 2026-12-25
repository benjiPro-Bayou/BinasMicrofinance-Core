import type { Metadata } from 'next';
import { OneLimit } from './one-limit';

export const metadata: Metadata = { title: 'Office limit' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  return <OneLimit id={(await params).id} />;
}
