import type { Metadata } from 'next';
import { notFound } from 'next/navigation';
import { environment } from '@binas/staff-web/environment';
import { Parts } from './parts';

export const metadata: Metadata = { title: 'Parts' };

/** Every shared part with samples, to look at and for the browser tests. Not in live. */
export default function Page() {
  if (environment() === 'live') notFound();
  return <Parts />;
}
