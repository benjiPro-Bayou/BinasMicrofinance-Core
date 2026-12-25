import type { Metadata } from 'next';
import { LateLoans } from '../../../shared/late-loans/list';

export const metadata: Metadata = { title: 'Late loans' };
export default function Page() {
  return <LateLoans />;
}
