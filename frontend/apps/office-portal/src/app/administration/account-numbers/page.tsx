import type { Metadata } from 'next';
import { AccountNumbers } from './account-numbers';

export const metadata: Metadata = { title: 'Account numbers' };
export default function Page() {
  return <AccountNumbers />;
}
