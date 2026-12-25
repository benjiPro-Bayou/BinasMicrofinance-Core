import type { Metadata } from 'next';
import { LimitsAndBlocks } from './limits-and-blocks';

export const metadata: Metadata = { title: 'Limits and blocks' };
export default function Page() {
  return <LimitsAndBlocks />;
}
