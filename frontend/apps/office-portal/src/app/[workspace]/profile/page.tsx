import type { Metadata } from 'next';
import { Profile } from './profile';

export const metadata: Metadata = { title: 'My profile and password' };
export default function Page() {
  return <Profile />;
}
