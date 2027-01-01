import type { Metadata } from 'next';
import { PartnerPayments } from './partner-payments';

export const metadata: Metadata = { title: 'Partner payments' };
export default function Page() {
  return <PartnerPayments />;
}
