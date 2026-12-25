import type { Metadata } from 'next';
import { KindToCheck } from '@binas/staff-web/pages/to-check';

export const metadata: Metadata = { title: 'Clients to approve' };
export default function Page() {
  return <KindToCheck kind="clients" title="Clients to approve" />;
}
