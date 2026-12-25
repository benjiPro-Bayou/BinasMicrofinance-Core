import type { Metadata } from 'next';
import { StandingPage } from '../../../shared/accounts/transfers';

export const metadata: Metadata = { title: 'Standing instructions' };
export default function Page() {
  return <StandingPage />;
}
