import type { Metadata } from 'next';
import { Send } from './send';

export const metadata: Metadata = { title: 'Send money to another bank' };
export default function Page() {
  return <Send />;
}
