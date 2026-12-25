import type { Metadata } from 'next';
import { TakeBack } from './take-back';

export const metadata: Metadata = { title: 'Take a payment back' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  return <TakeBack id={(await params).id} />;
}
