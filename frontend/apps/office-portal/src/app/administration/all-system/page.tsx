import type { Metadata } from 'next';
import { AllSystem } from './all-system';

export const metadata: Metadata = { title: 'All system' };
export default function Page() {
  return <AllSystem />;
}
