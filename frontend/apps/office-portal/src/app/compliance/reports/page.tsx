import type { Metadata } from 'next';
import { AuthorityReports } from './reports';

export const metadata: Metadata = { title: 'Reports for the authority' };
export default function Page() {
  return <AuthorityReports />;
}
