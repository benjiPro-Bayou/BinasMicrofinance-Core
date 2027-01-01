import type { Metadata } from 'next';
import { OnePot } from './one-pot';

export const metadata: Metadata = { title: 'Money with a partner' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return <OnePot key={id} id={id} />;
}
