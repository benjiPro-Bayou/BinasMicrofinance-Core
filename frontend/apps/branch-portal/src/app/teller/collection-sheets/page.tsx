import type { Metadata } from 'next';
import { Sheets } from './sheets';

export const metadata: Metadata = { title: 'Collection sheets' };
export default function Page() {
  return <Sheets />;
}
