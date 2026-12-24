import type { Metadata } from 'next';
import { Report } from './report';

export const metadata: Metadata = { title: 'Report' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return <Report key={id} id={id} />;
}
