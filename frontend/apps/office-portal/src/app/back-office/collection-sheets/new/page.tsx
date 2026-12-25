import type { Metadata } from 'next';
import { NewSheet } from '../../../../shared/collection-sheets/write';

export const metadata: Metadata = { title: 'New collection sheet' };
export default async function Page({ searchParams }: { searchParams: Promise<{ group?: string }> }) {
  return <NewSheet group={(await searchParams).group} />;
}
