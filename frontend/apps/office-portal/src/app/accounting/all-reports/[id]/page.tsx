import type { Metadata } from 'next';
import { ReportById } from '@binas/staff-web/pages/reports';

export const metadata: Metadata = { title: 'Accounting report' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return <ReportById key={id} id={id} home="/accounting/all-reports" name="All reports" />;
}
