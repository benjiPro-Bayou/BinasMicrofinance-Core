import type { Metadata } from 'next';
import { Employees } from './employees';

export const metadata: Metadata = { title: 'Employees' };
export default function Page() {
  return <Employees />;
}
