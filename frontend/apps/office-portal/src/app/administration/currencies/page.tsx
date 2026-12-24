import type { Metadata } from 'next';
import { Currencies } from './currencies';

export const metadata: Metadata = { title: 'Currencies' };
export default function Page() {
  return <Currencies />;
}
