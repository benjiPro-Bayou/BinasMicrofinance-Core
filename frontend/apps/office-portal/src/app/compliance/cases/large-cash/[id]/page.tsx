import type { Metadata } from 'next';
import { LargePage } from './large';

export const metadata: Metadata = { title: 'Large cash' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return <LargePage key={id} id={id} />;
}
