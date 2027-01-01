import type { Metadata } from 'next';
import { SharedPhone } from '../../../../shared/phones/phone';

export const metadata: Metadata = { title: 'Phone with its clients' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return <SharedPhone key={id} id={id} />;
}
