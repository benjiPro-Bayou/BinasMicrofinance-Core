import type { Metadata } from 'next';
import { OneSource } from './one-source';

export const metadata: Metadata = { title: 'Statement and books' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return <OneSource key={id} id={id} />;
}
