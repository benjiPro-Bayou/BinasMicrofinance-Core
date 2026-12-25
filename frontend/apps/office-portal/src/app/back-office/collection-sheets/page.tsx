import type { Metadata } from 'next';
import { CollectionSheets } from '../../../shared/collection-sheets/list';

export const metadata: Metadata = { title: 'Collection sheets' };
export default function Page() {
  return <CollectionSheets />;
}
