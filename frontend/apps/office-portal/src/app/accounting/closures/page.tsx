import type { Metadata } from 'next';
import { Closures } from './closures';

export const metadata: Metadata = { title: 'Closures' };
export default async function Page({ searchParams }: { searchParams: Promise<{ tab?: string; before?: string }> }) {
  const { tab, before } = await searchParams;
  return <Closures key={`${tab} ${before}`} tab={tab} before={before} />;
}
