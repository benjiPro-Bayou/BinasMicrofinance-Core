import type { Metadata } from 'next';
import { Committee } from './committee';

export const metadata: Metadata = { title: 'Credit committee' };
export default function Page() {
  return <Committee />;
}
