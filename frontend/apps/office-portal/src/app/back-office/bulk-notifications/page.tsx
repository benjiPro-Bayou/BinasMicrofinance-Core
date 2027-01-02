import type { Metadata } from 'next';
import { Bulk } from './bulk';

export const metadata: Metadata = { title: 'Bulk notifications' };
export default async function Page({ searchParams }: { searchParams: Promise<{ tab?: string }> }) {
  const { tab } = await searchParams;
  return <Bulk key={tab} tab={tab} />;
}
