import type { Metadata } from 'next';
import { IncomeStatement } from './income-statement';

export const metadata: Metadata = { title: 'Income statement' };
export default function Page() {
  return <IncomeStatement />;
}
