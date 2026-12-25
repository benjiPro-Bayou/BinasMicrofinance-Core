import type { Metadata } from 'next';
import { NewApplication } from '../../../../shared/loans/edit';

export const metadata: Metadata = { title: 'New loan application' };
export default function Page() {
  return <NewApplication />;
}
