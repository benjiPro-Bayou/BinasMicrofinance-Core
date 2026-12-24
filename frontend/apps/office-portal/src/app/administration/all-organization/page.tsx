import type { Metadata } from 'next';
import { AllOrganization } from './all-organization';

export const metadata: Metadata = { title: 'All organization' };
export default function Page() {
  return <AllOrganization />;
}
