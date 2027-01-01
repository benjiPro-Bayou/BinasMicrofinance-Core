import type { Metadata } from 'next';
import { OnePartner } from './one-partner';

export const metadata: Metadata = { title: 'Partner' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return <OnePartner key={id} id={id} />;
}
