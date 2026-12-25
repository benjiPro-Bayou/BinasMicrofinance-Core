import type { Metadata } from 'next';
import { Deposit } from './deposit';

export const metadata: Metadata = { title: 'Deposit' };
export default function Page() {
  return <Deposit />;
}
