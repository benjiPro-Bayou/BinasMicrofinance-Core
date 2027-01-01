import type { Metadata } from 'next';
import { AppRequestPage } from '../../../../shared/app-requests/request';

export const metadata: Metadata = { title: 'Request from the app' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return <AppRequestPage key={id} id={id} />;
}
