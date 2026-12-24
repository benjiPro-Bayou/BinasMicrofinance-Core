import type { Metadata } from 'next';
import { Choose } from './choose';

export const metadata: Metadata = { title: 'One report' };
export default async function Page({ searchParams }: { searchParams: Promise<{ report?: string }> }) {
  const { report } = await searchParams;
  return <Choose key={report} id={report} />;
}
