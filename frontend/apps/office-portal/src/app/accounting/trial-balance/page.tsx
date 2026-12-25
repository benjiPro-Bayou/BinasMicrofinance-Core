import type { Metadata } from 'next';
import { TrialBalance } from './trial-balance';

export const metadata: Metadata = { title: 'Trial balance' };
export default function Page() {
  return <TrialBalance />;
}
