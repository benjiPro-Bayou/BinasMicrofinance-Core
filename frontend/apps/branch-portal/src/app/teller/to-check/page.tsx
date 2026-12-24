import type { Metadata } from 'next';
import { MyRequests } from '@binas/staff-web/pages/to-check';

export const metadata: Metadata = { title: 'My requests' };
export default function Page() {
  return <MyRequests />;
}
