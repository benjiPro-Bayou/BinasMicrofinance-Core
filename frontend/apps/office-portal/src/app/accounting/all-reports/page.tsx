import type { Metadata } from 'next';
import { Reports } from './reports';

export const metadata: Metadata = { title: 'Accounting reports' };
export default function Page() {
  return <Reports />;
}
