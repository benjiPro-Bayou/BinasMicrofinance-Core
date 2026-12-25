import type { Metadata } from 'next';
import { CashCount } from './cash-count';

export const metadata: Metadata = { title: 'Cash count' };
export default function Page() {
  return <CashCount />;
}
