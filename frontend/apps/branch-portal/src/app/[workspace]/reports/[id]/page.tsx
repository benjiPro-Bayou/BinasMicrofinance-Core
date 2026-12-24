import type { Metadata } from 'next';
import { ReportById } from '@binas/staff-web/pages/reports';

export const metadata: Metadata = { title: 'Report' };
export default async function Page({ params }: { params: Promise<{ workspace: string; id: string }> }) {
  const { workspace, id } = await params;
  return <ReportById key={id} id={id} home={`/${workspace}/reports`} name="Reports" />;
}
