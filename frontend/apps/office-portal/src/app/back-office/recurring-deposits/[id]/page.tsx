import type { Metadata } from 'next';
import { AccountPage } from '../../../../shared/accounts/account';

export const metadata: Metadata = { title: 'Recurring deposit' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return <AccountPage key={id} id={id} kind="recurring_deposit" />;
}
