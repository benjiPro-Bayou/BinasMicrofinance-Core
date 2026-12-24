import type { Metadata } from 'next';
import { Employee } from './employee';

export const metadata: Metadata = { title: 'Employee' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return <Employee key={id} id={id} />;
}
