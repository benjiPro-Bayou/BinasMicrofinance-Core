import type { Metadata } from 'next';
import { ClientPage } from './client';

export const metadata: Metadata = { title: 'Client' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return <ClientPage key={id} id={id} />;
}
