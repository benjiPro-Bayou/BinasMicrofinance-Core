import type { Metadata } from 'next';
import { SecretsVault } from './secrets-vault';

export const metadata: Metadata = { title: 'Secrets vault' };
export default function Page() {
  return <SecretsVault />;
}
