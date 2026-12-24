import type { Metadata } from 'next';
import { Forgot } from '@binas/staff-web/pages/forgot';

export const metadata: Metadata = { title: 'Forgot password or first sign in' };
export default function Page() {
  return <Forgot />;
}
