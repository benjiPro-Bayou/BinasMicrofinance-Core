import type { Metadata } from 'next';
import { ReportsHere } from './reports';

export const metadata: Metadata = { title: 'Reports' };
export default async function Page({ searchParams }: { searchParams: Promise<{ tab?: string }> }) {
  return <ReportsHere tab={(await searchParams).tab} />;
}
