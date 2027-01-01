import type { Metadata } from 'next';
import { AliasPage } from '../../../../../shared/aliases/alias';

export const metadata: Metadata = { title: 'Alias of a client' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return <AliasPage key={id} id={id} />;
}
