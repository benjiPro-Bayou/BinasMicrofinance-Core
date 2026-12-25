import type { Metadata } from 'next';
import { OneSending } from '@binas/staff-web/pages/reports-kept';

export const metadata: Metadata = { title: 'Report sent by time' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return <OneSending key={id} id={id} home="/back-office/reports" />;
}
