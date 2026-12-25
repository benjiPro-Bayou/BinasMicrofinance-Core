import type { Metadata } from 'next';
import { KindToCheck } from '@binas/staff-web/pages/to-check';

export const metadata: Metadata = { title: 'New terms and losses' };
export default function Page() {
  return <KindToCheck kind="terms" title="New terms and losses" />;
}
