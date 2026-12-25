import type { Metadata } from 'next';
import { Suspense } from './suspense';

export const metadata: Metadata = { title: 'Suspense' };
export default async function Page({ searchParams }: { searchParams: Promise<{ tab?: string }> }) {
  const { tab } = await searchParams;
  return <Suspense key={tab} tab={tab} />;
}
