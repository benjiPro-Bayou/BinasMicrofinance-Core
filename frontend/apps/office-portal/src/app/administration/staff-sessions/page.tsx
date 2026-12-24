import type { Metadata } from 'next';
import { StaffSessions } from './staff-sessions';

export const metadata: Metadata = { title: 'Staff sessions' };
export default function Page() {
  return <StaffSessions />;
}
