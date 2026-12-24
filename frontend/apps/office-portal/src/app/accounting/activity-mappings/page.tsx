import type { Metadata } from 'next';
import { Activities } from './activities';

export const metadata: Metadata = { title: 'Activity mappings' };
export default function Page() {
  return <Activities />;
}
