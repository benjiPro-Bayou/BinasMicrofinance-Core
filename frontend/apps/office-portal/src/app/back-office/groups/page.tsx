import type { Metadata } from 'next';
import { Groups } from '../../../shared/groups/list';

export const metadata: Metadata = { title: 'Groups' };
export default function Page() {
  return <Groups kind="group" />;
}
