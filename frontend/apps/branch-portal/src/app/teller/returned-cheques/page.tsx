import type { Metadata } from 'next';
import { Cheques } from './cheques';

export const metadata: Metadata = { title: 'Returned cheques' };
export default function Page() {
  return <Cheques />;
}
