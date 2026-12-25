import type { Metadata } from 'next';
import { DeathPage } from '../../../../shared/deaths/case';

export const metadata: Metadata = { title: 'Death of a client' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return <DeathPage key={id} id={id} />;
}
