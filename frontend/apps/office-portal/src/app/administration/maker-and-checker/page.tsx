import type { Metadata } from 'next';
import { MakerAndChecker } from './maker-and-checker';

export const metadata: Metadata = { title: 'Maker and checker' };
export default function Page() {
  return <MakerAndChecker />;
}
