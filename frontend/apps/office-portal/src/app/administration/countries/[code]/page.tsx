import type { Metadata } from 'next';
import { Country } from './country';

export const metadata: Metadata = { title: 'Country' };
export default async function Page({ params }: { params: Promise<{ code: string }> }) {
  const { code } = await params;
  return <Country key={code} code={code} />;
}
