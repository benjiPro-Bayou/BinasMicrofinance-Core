import type { Metadata } from 'next';
import { Calendar } from './calendar';

export const metadata: Metadata = { title: 'Working days and holidays' };
export default function Page() {
  return <Calendar />;
}
