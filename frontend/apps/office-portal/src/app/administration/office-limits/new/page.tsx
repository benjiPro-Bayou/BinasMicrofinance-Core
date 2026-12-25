import type { Metadata } from 'next';
import { NewLimit } from './new-limit';

export const metadata: Metadata = { title: 'New limit' };
export default function Page() {
  return <NewLimit />;
}
