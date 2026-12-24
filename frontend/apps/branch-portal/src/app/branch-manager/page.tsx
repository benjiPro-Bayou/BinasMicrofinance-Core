import type { Metadata } from 'next';
import { Home } from './home';

export const metadata: Metadata = { title: 'Branch manager' };
export default function Page() {
  return <Home />;
}
