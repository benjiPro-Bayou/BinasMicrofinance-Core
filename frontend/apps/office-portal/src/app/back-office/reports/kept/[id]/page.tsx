import type { Metadata } from 'next';
import { KeptReport } from '@binas/staff-web/pages/reports-kept';

export const metadata: Metadata = { title: 'Kept report' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return <KeptReport key={id} id={id} home="/back-office/reports" />;
}
