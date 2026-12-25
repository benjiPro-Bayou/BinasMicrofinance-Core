import type { Metadata } from 'next';
import { OneList } from './one-list';

export const metadata: Metadata = { title: 'Watch list' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return <OneList key={id} id={id} />;
}
