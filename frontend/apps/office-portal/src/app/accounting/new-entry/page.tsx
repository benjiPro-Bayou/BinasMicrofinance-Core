import type { Metadata } from 'next';
import { NewEntry } from './new-entry';

export const metadata: Metadata = { title: 'New journal entry' };
export default function Page() {
  return <NewEntry />;
}
