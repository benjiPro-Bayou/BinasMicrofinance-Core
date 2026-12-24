import type { Metadata } from 'next';
import { ReportPage } from '@binas/staff-web/reports';

export const metadata: Metadata = { title: 'Trial balance' };
export default function Page() {
  return <ReportPage name="Trial balance" crumb="Reports" />;
}
