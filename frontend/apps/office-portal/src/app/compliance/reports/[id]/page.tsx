import type { Metadata } from 'next';
import { ReportOfPeriod } from './report';

export const metadata: Metadata = { title: 'Report for the authority' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return <ReportOfPeriod key={id} id={id} />;
}
