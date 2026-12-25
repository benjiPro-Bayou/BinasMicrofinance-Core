import type { Metadata } from 'next';
import { Remittances } from './remittances';

export const metadata: Metadata = { title: 'Remittances' };
export default function Page() {
  return <Remittances />;
}
