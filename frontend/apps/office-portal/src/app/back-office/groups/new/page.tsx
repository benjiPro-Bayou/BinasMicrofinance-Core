import type { Metadata } from 'next';
import { NewGroup } from '../../../../shared/groups/new';

export const metadata: Metadata = { title: 'New group' };
export default function Page() {
  return <NewGroup kind="group" />;
}
