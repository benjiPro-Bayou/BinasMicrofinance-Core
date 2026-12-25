import type { Metadata } from 'next';
import { Applications } from '../../../shared/loans/list';

export const metadata: Metadata = { title: 'Loan applications' };
export default function Page() {
  return <Applications />;
}
