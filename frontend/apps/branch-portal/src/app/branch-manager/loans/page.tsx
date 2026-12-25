import type { Metadata } from 'next';
import { KindToCheck } from '@binas/staff-web/pages/to-check';

export const metadata: Metadata = { title: 'Loans to approve' };
export default function Page() {
  return <KindToCheck kind="loans" title="Loans to approve" />;
}
