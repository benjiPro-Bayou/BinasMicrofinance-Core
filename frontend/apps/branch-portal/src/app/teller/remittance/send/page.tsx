import type { Metadata } from 'next';
import { Send } from './send';

export const metadata: Metadata = { title: 'Send money by name' };
export default function Page() {
  return <Send />;
}
