import type { Metadata } from 'next';
import { OneItem } from './one-item';

export const metadata: Metadata = { title: 'Money not matched yet' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  return <OneItem id={(await params).id} />;
}
