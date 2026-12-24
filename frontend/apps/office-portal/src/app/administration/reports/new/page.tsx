import type { Metadata } from 'next';
import { NewReport } from '../form';

export const metadata: Metadata = { title: 'New report' };
export default function Page() {
  return <NewReport />;
}
