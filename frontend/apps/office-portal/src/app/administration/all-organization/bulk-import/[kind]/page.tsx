import type { Metadata } from 'next';
import { OneKind } from '../one-kind';

export const metadata: Metadata = { title: 'Bulk import' };
export default async function Page({ params }: { params: Promise<{ kind: string }> }) {
  const { kind } = await params;
  return <OneKind key={kind} kind={kind} />;
}
