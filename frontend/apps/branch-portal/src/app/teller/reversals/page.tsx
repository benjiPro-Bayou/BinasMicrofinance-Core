import type { Metadata } from 'next';
import { Reversals } from './reversals';

export const metadata: Metadata = { title: 'Reversals' };
export default function Page() {
  return <Reversals />;
}
