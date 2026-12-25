import type { Metadata } from 'next';
import { LoanPage } from '../../../../shared/loans/loan';

export const metadata: Metadata = { title: 'Loan' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return <LoanPage key={id} id={id} />;
}
