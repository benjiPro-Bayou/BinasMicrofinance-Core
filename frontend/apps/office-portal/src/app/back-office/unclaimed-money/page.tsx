import type { Metadata } from 'next';
import { UnclaimedPage } from '../../../shared/accounts/unclaimed';

export const metadata: Metadata = { title: 'Unclaimed money' };
export default function Page() {
  return <UnclaimedPage />;
}
