import type { Metadata } from 'next';
import { EditClient } from './edit-client';

export const metadata: Metadata = { title: 'Change a client' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return <EditClient key={id} id={id} />;
}
