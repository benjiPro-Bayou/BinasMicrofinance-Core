import type { Metadata } from 'next';
import { NewCase } from './new-case';

export const metadata: Metadata = { title: 'New case' };
export default function Page() {
  return <NewCase />;
}
