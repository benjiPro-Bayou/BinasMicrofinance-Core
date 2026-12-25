import type { Metadata } from 'next';
import { ToAccept } from './to-accept';

export const metadata: Metadata = { title: 'Cash to accept' };
export default function Page() {
  return <ToAccept />;
}
