import type { Metadata } from 'next';
import { notFound } from 'next/navigation';
import { kinds, type Kind } from '../../../../shared/numbers';
import { NumberFormat } from './format';

export const metadata: Metadata = { title: 'Account number' };
export default async function Page({ params }: { params: Promise<{ kind: string }> }) {
  const { kind } = await params;
  if (!Object.hasOwn(kinds, kind)) notFound();
  return <NumberFormat kind={kind as Kind} />;
}
