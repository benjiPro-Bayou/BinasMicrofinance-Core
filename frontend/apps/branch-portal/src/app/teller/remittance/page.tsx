import type { Metadata } from 'next';
import { PayOut } from './pay-out';

export const metadata: Metadata = { title: 'Remittance' };
export default function Page() {
  return <PayOut />;
}
