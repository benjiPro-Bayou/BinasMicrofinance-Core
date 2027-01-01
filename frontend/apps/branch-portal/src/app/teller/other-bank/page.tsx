import type { Metadata } from 'next';
import { Payments } from './payments';

export const metadata: Metadata = { title: 'To another bank' };
export default function Page() {
  return <Payments />;
}
