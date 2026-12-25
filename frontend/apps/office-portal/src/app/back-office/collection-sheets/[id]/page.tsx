import type { Metadata } from 'next';
import { SheetPage } from '../../../../shared/collection-sheets/one';

export const metadata: Metadata = { title: 'Collection sheet' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return <SheetPage key={id} id={id} />;
}
