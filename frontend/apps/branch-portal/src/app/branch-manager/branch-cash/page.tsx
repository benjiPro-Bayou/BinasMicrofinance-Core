import type { Metadata } from 'next';
import { BranchCash } from './branch-cash';

export const metadata: Metadata = { title: 'Branch cash' };
export default function Page() {
  return <BranchCash />;
}
