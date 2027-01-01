import type { Metadata } from 'next';
import { Home } from './home';

export const metadata: Metadata = { title: 'Back office' };
export default function Page() {
  return <Home />;
}
