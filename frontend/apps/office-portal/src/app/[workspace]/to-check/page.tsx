import type { Metadata } from 'next';
import { ToCheck } from '@binas/staff-web/pages/to-check';

export const metadata: Metadata = { title: 'To check' };
export default function Page() {
  return <ToCheck />;
}
