import type { Metadata } from 'next';
import { FrequentPostings } from './frequent-postings';

export const metadata: Metadata = { title: 'Frequent postings' };
export default function Page() {
  return <FrequentPostings />;
}
