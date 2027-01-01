import type { Metadata } from 'next';
import { GiveBack } from './give-back';

export const metadata: Metadata = { title: 'Give cash back' };
export default function Page() {
  return <GiveBack />;
}
