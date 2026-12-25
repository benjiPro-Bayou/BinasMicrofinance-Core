import type { Metadata } from 'next';
import { NewShares } from '../../../../shared/shares/new';

export const metadata: Metadata = { title: 'New share account' };
export default async function Page({ searchParams }: { searchParams: Promise<{ client?: string }> }) {
  const { client } = await searchParams;
  return <NewShares key={client} client={client} />;
}
