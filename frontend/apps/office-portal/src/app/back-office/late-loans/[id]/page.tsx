import type { Metadata } from 'next';
import { LateLoanPage } from '../../../../shared/late-loans/loan';

export const metadata: Metadata = { title: 'Late loan' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return <LateLoanPage key={id} id={id} />;
}
