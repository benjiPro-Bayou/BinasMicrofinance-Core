import type { Metadata } from 'next';
import { Payouts } from './payouts';

export const metadata: Metadata = { title: 'Loans to pay out' };
export default function Page() {
  return <Payouts />;
}
