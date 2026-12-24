import type { Metadata } from 'next';
import { Users } from './users';

export const metadata: Metadata = { title: 'Users' };
export default async function Page({ searchParams }: { searchParams: Promise<{ new?: string }> }) {
  return <Users add={(await searchParams).new !== undefined} />;
}
