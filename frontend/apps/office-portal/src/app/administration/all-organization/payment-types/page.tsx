import type { Metadata } from 'next';
import { PaymentTypes } from './payment-types';

export const metadata: Metadata = { title: 'Payment types' };
export default function Page() {
  return <PaymentTypes />;
}
