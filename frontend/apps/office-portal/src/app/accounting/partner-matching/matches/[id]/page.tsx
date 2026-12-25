import type { Metadata } from 'next';
import { OneMatch } from './one-match';

export const metadata: Metadata = { title: 'Matched lines' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return <OneMatch key={id} id={id} />;
}
