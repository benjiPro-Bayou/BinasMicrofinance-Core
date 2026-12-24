import type { Metadata } from 'next';
import { Countries } from './countries';

export const metadata: Metadata = { title: 'Countries' };
export default function Page() {
  return <Countries />;
}
