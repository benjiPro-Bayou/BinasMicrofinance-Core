import type { Metadata } from 'next';
import { PhonePage } from '../../../../../shared/phones/registration';

export const metadata: Metadata = { title: 'Phone of a client' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return <PhonePage key={id} id={id} />;
}
