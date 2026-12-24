import type { Metadata } from 'next';
import { OneSystem } from './one-system';

export const metadata: Metadata = { title: 'Other system' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  return <OneSystem id={(await params).id} />;
}
