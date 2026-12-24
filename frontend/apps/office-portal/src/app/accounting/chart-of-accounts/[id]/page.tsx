import type { Metadata } from 'next';
import { AccountPage } from './account';

export const metadata: Metadata = { title: 'Account' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  return <AccountPage id={(await params).id} />;
}
