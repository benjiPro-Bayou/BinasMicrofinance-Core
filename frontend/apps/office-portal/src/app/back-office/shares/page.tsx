import type { Metadata } from 'next';
import { SharesPage } from '../../../shared/shares/list';

export const metadata: Metadata = { title: 'Shares' };
export default function Page() {
  return <SharesPage />;
}
