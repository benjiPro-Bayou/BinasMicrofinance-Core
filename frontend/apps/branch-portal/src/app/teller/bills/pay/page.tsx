import type { Metadata } from 'next';
import { Pay } from './pay';

export const metadata: Metadata = { title: 'Pay a bill' };
export default function Page() {
  return <Pay />;
}
