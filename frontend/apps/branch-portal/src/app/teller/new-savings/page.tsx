import type { Metadata } from 'next';
import { NewSavings } from './new-savings';

export const metadata: Metadata = { title: 'New savings' };
export default function Page() {
  return <NewSavings />;
}
