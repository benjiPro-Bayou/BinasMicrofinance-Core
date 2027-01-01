import type { Metadata } from 'next';
import { Chart } from './chart';

export const metadata: Metadata = { title: 'Chart of accounts' };
export default function Page() {
  return <Chart />;
}
