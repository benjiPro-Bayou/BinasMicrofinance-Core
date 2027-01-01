import type { Metadata } from 'next';
import { WatchList } from './watch-list';

export const metadata: Metadata = { title: 'Watch list' };
export default async function Page({ searchParams }: { searchParams: Promise<{ tab?: string }> }) {
  const { tab } = await searchParams;
  return <WatchList key={tab} tab={tab} />;
}
