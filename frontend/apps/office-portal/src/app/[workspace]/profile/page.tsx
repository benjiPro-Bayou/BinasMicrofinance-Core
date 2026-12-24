import type { Metadata } from 'next';
import { Profile } from '@binas/staff-web/pages/profile';

export const metadata: Metadata = { title: 'My profile and password' };
export default function Page() {
  return <Profile />;
}
