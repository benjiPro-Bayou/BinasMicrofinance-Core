import type { Metadata } from 'next';
import { Withdrawal } from './withdrawal';

export const metadata: Metadata = { title: 'Withdrawal' };
export default function Page() {
  return <Withdrawal />;
}
