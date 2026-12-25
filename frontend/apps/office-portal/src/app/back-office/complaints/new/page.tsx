import type { Metadata } from 'next';
import { NewComplaint } from '../../../../shared/complaints/form';

export const metadata: Metadata = { title: 'New complaint' };
export default function Page() {
  return <NewComplaint />;
}
