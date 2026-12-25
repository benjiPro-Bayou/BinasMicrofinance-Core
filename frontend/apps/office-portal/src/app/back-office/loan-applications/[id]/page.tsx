import type { Metadata } from 'next';
import { ApplicationPage } from '../../../../shared/loans/application';

export const metadata: Metadata = { title: 'Loan application' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return <ApplicationPage key={id} id={id} />;
}
