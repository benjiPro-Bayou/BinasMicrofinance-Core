import type { Metadata } from 'next';
import { RulesOf } from './rules-of';

export const metadata: Metadata = { title: 'Who checks' };
export default async function Page({ params }: { params: Promise<{ action: string }> }) {
  return <RulesOf action={decodeURIComponent((await params).action)} />;
}
