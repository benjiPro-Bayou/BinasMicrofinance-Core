import type { Metadata } from 'next';
import { EndOfDay } from './end-of-day';

export const metadata: Metadata = { title: 'End of day' };
export default function Page() {
  return <EndOfDay />;
}
