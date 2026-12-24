import type { Metadata } from 'next';
import { Reports } from '@binas/staff-web/pages/reports';

export const metadata: Metadata = { title: 'Reports' };
export default async function Page({ params }: { params: Promise<{ workspace: string }> }) {
  return <Reports at={`/${(await params).workspace}/reports`} />;
}
