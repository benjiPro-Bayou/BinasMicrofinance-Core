import type { Metadata } from 'next';
import { ReportPage } from '../../../shared/reports';

export const metadata: Metadata = { title: 'Balance sheet' };
export default function Page() {
  return <ReportPage name="Balance sheet" crumb="Reports" />;
}
