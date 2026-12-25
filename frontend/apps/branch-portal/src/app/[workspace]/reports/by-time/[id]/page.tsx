import type { Metadata } from 'next';
import { OneSending } from '@binas/staff-web/pages/reports-kept';

export const metadata: Metadata = { title: 'Report sent by time' };
export default async function Page({ params }: { params: Promise<{ workspace: string; id: string }> }) {
  const { workspace, id } = await params;
  return <OneSending key={id} id={id} home={`/${workspace}/reports`} />;
}
