import type { Metadata } from 'next';
import { Made } from './made';

export const metadata: Metadata = { title: 'Settlement' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return <Made key={id} id={id} />;
}
