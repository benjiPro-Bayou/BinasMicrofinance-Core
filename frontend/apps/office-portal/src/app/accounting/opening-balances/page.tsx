import type { Metadata } from 'next';
import { OpeningBalances } from './opening-balances';

export const metadata: Metadata = { title: 'Opening balances' };
export default function Page() {
  return <OpeningBalances />;
}
