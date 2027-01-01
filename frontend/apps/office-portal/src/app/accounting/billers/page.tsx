import type { Metadata } from 'next';
import { Billers } from './billers';

export const metadata: Metadata = { title: 'Billers' };
export default function Page() {
  return <Billers />;
}
