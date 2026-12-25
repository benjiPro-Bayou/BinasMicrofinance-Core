import type { Metadata } from 'next';
import { ComplaintPage } from '../../../../shared/complaints/complaint';

export const metadata: Metadata = { title: 'Complaint' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return <ComplaintPage key={id} id={id} />;
}
