import type { Metadata } from 'next';
import { LoanPayment } from './loan-payment';

export const metadata: Metadata = { title: 'Loan payment' };
export default function Page() {
  return <LoanPayment />;
}
