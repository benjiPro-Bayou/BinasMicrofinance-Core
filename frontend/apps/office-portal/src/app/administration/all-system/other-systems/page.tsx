import type { Metadata } from 'next';
import { OtherSystems } from './other-systems';

export const metadata: Metadata = { title: 'Other systems' };
export default function Page() {
  return <OtherSystems />;
}
