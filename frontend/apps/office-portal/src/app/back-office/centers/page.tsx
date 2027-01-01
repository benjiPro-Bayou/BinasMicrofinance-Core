import type { Metadata } from 'next';
import { Groups } from '../../../shared/groups/list';

export const metadata: Metadata = { title: 'Centers' };
export default function Page() {
  return <Groups kind="center" />;
}
