import type { Metadata } from 'next';
import { Notifications } from '@binas/staff-web/pages/notifications';

export const metadata: Metadata = { title: 'Notifications' };
export default function Page() {
  return <Notifications />;
}
