import type { Metadata } from 'next';
import { SharePage } from '../../../../shared/shares/account';

export const metadata: Metadata = { title: 'Share account' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return <SharePage key={id} id={id} />;
}
