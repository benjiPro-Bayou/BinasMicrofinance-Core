import type { Metadata } from 'next';
import { Prefunded } from './prefunded';

export const metadata: Metadata = { title: 'Prefunded accounts' };
export default function Page() {
  return <Prefunded />;
}
