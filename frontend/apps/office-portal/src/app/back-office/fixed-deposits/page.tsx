import type { Metadata } from 'next';
import { AccountsPage } from '../../../shared/accounts/list';

export const metadata: Metadata = { title: 'Fixed deposits' };
export default function Page() {
  return <AccountsPage kind="fixed_deposit" />;
}
