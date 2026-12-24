import type { Metadata } from 'next';
import { User } from './user';

export const metadata: Metadata = { title: 'User' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  return <User id={(await params).id} />;
}
