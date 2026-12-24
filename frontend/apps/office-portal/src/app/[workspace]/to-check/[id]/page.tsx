import type { Metadata } from 'next';
import { Request } from '@binas/staff-web/pages/request';

export const metadata: Metadata = { title: 'Request' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  return <Request id={(await params).id} />;
}
