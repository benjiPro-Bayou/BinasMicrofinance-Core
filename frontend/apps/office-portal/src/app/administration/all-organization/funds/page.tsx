import type { Metadata } from 'next';
import { Funds } from './funds';

export const metadata: Metadata = { title: 'Funds' };
export default function Page() {
  return <Funds />;
}
