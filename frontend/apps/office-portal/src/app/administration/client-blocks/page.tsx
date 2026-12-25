import type { Metadata } from 'next';
import { ClientBlocksPage } from './client-blocks';

export const metadata: Metadata = { title: 'Client blocks' };
export default function Page() {
  return <ClientBlocksPage />;
}
