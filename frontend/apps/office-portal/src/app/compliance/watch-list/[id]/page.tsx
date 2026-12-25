import type { Metadata } from 'next';
import { OneHit } from './one-hit';

export const metadata: Metadata = { title: 'Name like one on a list' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return <OneHit key={id} id={id} />;
}
