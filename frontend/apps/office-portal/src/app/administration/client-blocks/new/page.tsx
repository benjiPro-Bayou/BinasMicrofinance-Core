import type { Metadata } from 'next';
import { NewBlock } from './new-block';

export const metadata: Metadata = { title: 'New block' };
export default function Page() {
  return <NewBlock />;
}
