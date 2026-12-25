import type { Metadata } from 'next';
import { Complaints } from '../../../shared/complaints/list';

export const metadata: Metadata = { title: 'Complaints' };
export default function Page() {
  return <Complaints />;
}
