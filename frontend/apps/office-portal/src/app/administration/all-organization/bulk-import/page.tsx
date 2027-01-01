import type { Metadata } from 'next';
import { BulkImport } from './bulk-import';

export const metadata: Metadata = { title: 'Bulk import' };
export default function Page() {
  return <BulkImport />;
}
