import type { Metadata } from 'next';
import { ReportPage } from '../../../shared/reports';

export const metadata: Metadata = { title: 'Income statement' };
export default function Page() {
  return <ReportPage name="Income statement" crumb="Reports" />;
}
