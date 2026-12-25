import type { Metadata } from 'next';
import { SmallWithdrawals } from '../../../shared/counter/small';

export const metadata: Metadata = { title: 'Small withdrawals' };
export default function Page() {
  return <SmallWithdrawals page="/supervisor/payments" />;
}
