import type { Metadata } from 'next';
import { SignIn } from '@binas/staff-web/pages/sign-in';
import { samePortal } from '@binas/staff-web/same-portal';

export const metadata: Metadata = { title: 'Sign in' };

export default async function Page({ searchParams }: { searchParams: Promise<{ to?: string | string[] }> }) {
  return <SignIn to={samePortal((await searchParams).to)} />;
}
