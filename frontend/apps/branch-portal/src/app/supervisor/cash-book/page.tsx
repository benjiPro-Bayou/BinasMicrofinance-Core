import type { Metadata } from 'next';
import { CashBook } from './cash-book';

export const metadata: Metadata = { title: 'Cash book' };
export default function Page() {
  return <CashBook />;
}
