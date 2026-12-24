import type { Metadata } from 'next';
import { Office } from './office';

export const metadata: Metadata = { title: 'Office' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return <Office key={id} id={id} />;
}
