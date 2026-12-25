import type { Metadata } from 'next';
import { PortfolioAtRisk } from './portfolio-at-risk';

export const metadata: Metadata = { title: 'Portfolio at risk' };
export default function Page() {
  return <PortfolioAtRisk />;
}
