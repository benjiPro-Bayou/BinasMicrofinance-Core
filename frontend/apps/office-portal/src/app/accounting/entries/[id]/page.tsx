import type { Metadata } from 'next';
import { Entry } from './entry';

export const metadata: Metadata = { title: 'Entry' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  return <Entry id={(await params).id} />;
}
