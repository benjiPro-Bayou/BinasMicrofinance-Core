import type { Metadata } from 'next';
import { OneBlock } from './one-block';

export const metadata: Metadata = { title: 'Client block' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  return <OneBlock id={(await params).id} />;
}
