import type { Metadata } from 'next';
import { WithPartner } from './with-partner';

export const metadata: Metadata = { title: 'Settlement with a partner' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return <WithPartner key={id} id={id} />;
}
