import type { Metadata } from 'next';
import { OneFile } from '../../one-file';

export const metadata: Metadata = { title: 'Bulk import' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return <OneFile key={id} id={id} />;
}
