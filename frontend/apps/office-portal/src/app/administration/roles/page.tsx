import type { Metadata } from 'next';
import { Roles } from './roles';

export const metadata: Metadata = { title: 'Roles and role matrix' };
export default function Page() {
  return <Roles />;
}
