import type { Metadata } from 'next';
import { Teller } from './teller';

export const metadata: Metadata = { title: 'Drawer' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  return <Teller id={(await params).id} />;
}
