import type { Metadata } from 'next';
import { Cheque } from './cheque';

export const metadata: Metadata = { title: 'Cheque' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  return <Cheque id={(await params).id} />;
}
