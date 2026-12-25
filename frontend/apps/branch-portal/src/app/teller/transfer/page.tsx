import type { Metadata } from 'next';
import { Transfer } from './transfer';

export const metadata: Metadata = { title: 'Transfer' };
export default function Page() {
  return <Transfer />;
}
