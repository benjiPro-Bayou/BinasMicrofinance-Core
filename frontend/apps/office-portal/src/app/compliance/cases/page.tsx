import type { Metadata } from 'next';
import { Cases } from './cases';

export const metadata: Metadata = { title: 'Cases' };
export default function Page() {
  return <Cases />;
}
