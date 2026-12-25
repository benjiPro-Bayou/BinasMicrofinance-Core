import type { Metadata } from 'next';
import { AccountsPage } from '../../../shared/accounts/list';

export const metadata: Metadata = { title: 'Savings' };
export default function Page() {
  return <AccountsPage kind="savings" />;
}
