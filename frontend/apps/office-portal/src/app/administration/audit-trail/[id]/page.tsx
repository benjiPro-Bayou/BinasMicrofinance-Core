import type { Metadata } from 'next';
import { AuditLine } from './audit-line';

export const metadata: Metadata = { title: 'Audit entry' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  return <AuditLine id={(await params).id} />;
}
