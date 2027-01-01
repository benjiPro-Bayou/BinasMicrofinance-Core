import type { Metadata } from 'next';
import { PayInCash } from '../pay/pay';

export const metadata: Metadata = { title: 'Pay a bill in cash' };
export default function Page() {
  return <PayInCash />;
}
