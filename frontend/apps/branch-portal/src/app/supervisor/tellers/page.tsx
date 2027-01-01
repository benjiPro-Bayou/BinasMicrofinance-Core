import type { Metadata } from 'next';
import { Tellers } from './tellers';

export const metadata: Metadata = { title: 'Tellers' };
export default function Page() {
  return <Tellers />;
}
