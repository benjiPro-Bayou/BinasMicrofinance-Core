import type { Metadata } from 'next';
import { Role } from './role';

export const metadata: Metadata = { title: 'Role' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  return <Role id={(await params).id} />;
}
