import type { Metadata } from 'next';
import { EditApplication } from '../../../../../shared/loans/edit';

export const metadata: Metadata = { title: 'Change the application' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return <EditApplication key={id} id={id} />;
}
