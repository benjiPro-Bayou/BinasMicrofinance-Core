import type { Metadata } from 'next';
import { AccountsPage } from '../../../shared/accounts/list';

export const metadata: Metadata = { title: 'Recurring deposits' };
export default function Page() {
  return <AccountsPage kind="recurring_deposit" />;
}
