import type { Metadata } from 'next';
import { VaultRequests } from './vault-requests';

export const metadata: Metadata = { title: 'Vault requests' };
export default function Page() {
  return <VaultRequests />;
}
