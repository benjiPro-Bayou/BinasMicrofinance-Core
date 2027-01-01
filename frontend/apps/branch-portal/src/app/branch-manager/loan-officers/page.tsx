import type { Metadata } from 'next';
import { LoanOfficers } from './loan-officers';

export const metadata: Metadata = { title: 'Loan officers' };
export default function Page() {
  return <LoanOfficers />;
}
