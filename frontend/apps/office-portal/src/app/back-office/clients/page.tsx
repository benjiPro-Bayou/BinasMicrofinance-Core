import type { Metadata } from 'next';
import { Clients } from './clients';

export const metadata: Metadata = { title: 'Clients' };
export default async function Page({ searchParams }: { searchParams: Promise<{ view?: string }> }) {
  const { view } = await searchParams;
  return <Clients key={view} view={view} />;
}
