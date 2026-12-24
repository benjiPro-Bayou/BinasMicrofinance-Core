import type { Metadata } from 'next';
import { AuditTrail } from './audit-trail';

export const metadata: Metadata = { title: 'Audit trail' };
export default function Page() {
  return <AuditTrail />;
}
