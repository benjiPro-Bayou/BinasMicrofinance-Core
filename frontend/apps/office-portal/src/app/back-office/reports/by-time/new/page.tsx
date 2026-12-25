import type { Metadata } from 'next';
import { NewSending } from '@binas/staff-web/pages/reports-kept';

export const metadata: Metadata = { title: 'Send a report by time' };
export default function Page() {
  return <NewSending home="/back-office/reports" />;
}
