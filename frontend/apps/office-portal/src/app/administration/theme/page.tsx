import type { Metadata } from 'next';
import { Theme } from './theme';

export const metadata: Metadata = { title: 'Theme' };
export default function Page() {
  return <Theme />;
}
