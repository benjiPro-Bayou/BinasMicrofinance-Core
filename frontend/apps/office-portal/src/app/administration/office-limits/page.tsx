import type { Metadata } from 'next';
import { OfficeLimitsPage } from './office-limits';

export const metadata: Metadata = { title: 'Office limits' };
export default function Page() {
  return <OfficeLimitsPage />;
}
