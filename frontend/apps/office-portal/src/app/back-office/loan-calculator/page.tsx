import type { Metadata } from 'next';
import { LoanCalculator } from './loan-calculator';

export const metadata: Metadata = { title: 'Loan calculator' };
export default function Page() {
  return <LoanCalculator />;
}
