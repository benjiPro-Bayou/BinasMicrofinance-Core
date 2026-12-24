import type { Metadata } from 'next';
import { Offices } from './offices';

export const metadata: Metadata = { title: 'Offices' };
export default function Page() {
  return <Offices />;
}
