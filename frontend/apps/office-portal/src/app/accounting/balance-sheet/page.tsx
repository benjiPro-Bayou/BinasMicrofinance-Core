import type { Metadata } from 'next';
import { BalanceSheet } from './balance-sheet';

export const metadata: Metadata = { title: 'Balance sheet' };
export default function Page() {
  return <BalanceSheet />;
}
