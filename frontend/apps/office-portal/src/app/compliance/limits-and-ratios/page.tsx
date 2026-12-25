import type { Metadata } from 'next';
import { Ratios } from './ratios';

export const metadata: Metadata = { title: 'Limits and ratios' };
export default function Page() {
  return <Ratios />;
}
