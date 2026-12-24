import type { Metadata } from 'next';
import Link from 'next/link';
import { PageHead } from '@binas/ui-web';
import { Run } from '../../run';

export const metadata: Metadata = { title: 'Jobs' };
export default async function Page({ params }: { params: Promise<{ job: string; run: string }> }) {
  const { job, run } = await params;
  return (
    <>
      <PageHead title="One run" crumb={<Link href={`/administration/jobs/${job}`}>Job</Link>} />
      <Run key={run} id={run} />
    </>
  );
}
