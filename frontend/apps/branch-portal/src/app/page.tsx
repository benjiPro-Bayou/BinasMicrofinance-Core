import type { Metadata } from 'next';
import { Start } from '@binas/staff-web/pages/start';

export const metadata: Metadata = { title: 'Start' };
export default function Page() {
  return <Start />;
}
