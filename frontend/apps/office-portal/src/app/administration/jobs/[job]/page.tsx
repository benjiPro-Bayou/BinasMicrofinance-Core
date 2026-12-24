import type { Metadata } from 'next';
import { Job } from './job';

export const metadata: Metadata = { title: 'Jobs' };
export default async function Page({ params }: { params: Promise<{ job: string }> }) {
  const { job } = await params;
  return <Job key={job} name={job} />;
}
