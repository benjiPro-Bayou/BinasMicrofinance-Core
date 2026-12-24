import type { Metadata } from 'next';
import { Calculation } from './calculation';

export const metadata: Metadata = { title: 'Calculation' };
export default function Page() {
  return <Calculation />;
}
