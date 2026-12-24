import type { Metadata } from 'next';
import { ChangeSecret } from './change-secret';

export const metadata: Metadata = { title: 'Change a password or key' };
export default async function Page({ params }: { params: Promise<{ secret: string }> }) {
  return <ChangeSecret name={(await params).secret} />;
}
