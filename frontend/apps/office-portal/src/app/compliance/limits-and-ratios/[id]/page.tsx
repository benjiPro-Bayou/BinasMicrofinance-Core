import type { Metadata } from 'next';
import { RatioPage } from './ratio';

export const metadata: Metadata = { title: 'Ratio' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return <RatioPage key={id} id={id} />;
}
