import type { Metadata } from 'next';
import { NewClient } from './new-client';

export const metadata: Metadata = { title: 'New client' };
export default async function Page({ searchParams }: { searchParams: Promise<{ draft?: string }> }) {
  const { draft } = await searchParams;
  return <NewClient key={draft} draft={draft} />;
}
