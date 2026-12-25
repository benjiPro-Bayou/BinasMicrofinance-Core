import type { Metadata } from 'next';
import { OneLine } from './one-line';

export const metadata: Metadata = { title: 'Line of a statement' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return <OneLine key={id} id={id} />;
}
