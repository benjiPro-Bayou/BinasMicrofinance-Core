import type { Metadata } from 'next';
import { NewSending } from '@binas/staff-web/pages/reports-kept';

export const metadata: Metadata = { title: 'Send a report by time' };
export default async function Page({ params }: { params: Promise<{ workspace: string }> }) {
  const { workspace } = await params;
  return <NewSending home={`/${workspace}/reports`} />;
}
