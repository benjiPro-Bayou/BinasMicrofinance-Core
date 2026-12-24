import type { Metadata } from 'next';
import { ReportPage } from '../../../shared/reports';

export const metadata: Metadata = { title: 'Trial balance' };
export default function Page() {
  return <ReportPage name="Trial balance" crumb="Reports" />;
}
