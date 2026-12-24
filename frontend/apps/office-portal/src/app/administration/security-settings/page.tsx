import type { Metadata } from 'next';
import { SecuritySettings } from './security-settings';

export const metadata: Metadata = { title: 'Security settings' };
export default function Page() {
  return <SecuritySettings />;
}
