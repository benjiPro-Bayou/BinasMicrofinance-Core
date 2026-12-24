import type { Metadata } from 'next';
import { Entries } from './entries';

export const metadata: Metadata = { title: 'Journal entries' };
export default function Page() {
  return <Entries />;
}
