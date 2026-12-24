import type { Metadata } from 'next';
import { Hooks } from './hooks';

export const metadata: Metadata = { title: 'Hooks' };
export default function Page() {
  return <Hooks />;
}
