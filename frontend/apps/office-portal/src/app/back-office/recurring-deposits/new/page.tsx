import type { Metadata } from 'next';
import { NewAccount } from '../../../../shared/accounts/new';

export const metadata: Metadata = { title: 'New recurring deposit' };
export default async function Page({ searchParams }: { searchParams: Promise<{ client?: string }> }) {
  const { client } = await searchParams;
  return <NewAccount key={client} client={client} kind="recurring_deposit" />;
}
