import type { Metadata } from 'next';
import { SignIn } from './sign-in';

export const metadata: Metadata = { title: 'Sign in' };

export default async function Page({ searchParams }: { searchParams: Promise<{ to?: string | string[] }> }) {
  const { to } = await searchParams;
  // Only a page of this portal: a false address must not lead somewhere else after the sign in.
  const safe = typeof to === 'string' && /^\/[a-z][a-z0-9/_-]*$/i.test(to) && !to.startsWith('/sign-in') ? to : '/';
  return <SignIn to={safe} />;
}
