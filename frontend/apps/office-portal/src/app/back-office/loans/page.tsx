import type { Metadata } from 'next';
import { Loans } from '../../../shared/loans/loans';

export const metadata: Metadata = { title: 'Loans' };
export default function Page() {
  return <Loans />;
}
