import type { Metadata } from 'next';
import { Home } from './home';

export const metadata: Metadata = { title: 'My drawer' };
export default function Page() {
  return <Home />;
}
