import type { Metadata } from 'next';
import { TransfersPage } from '../../../shared/accounts/transfers';

export const metadata: Metadata = { title: 'Transfer between accounts' };
export default function Page() {
  return <TransfersPage />;
}
