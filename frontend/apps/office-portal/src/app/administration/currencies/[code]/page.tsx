import type { Metadata } from 'next';
import { Currency } from './currency';

export const metadata: Metadata = { title: 'Currency' };
export default async function Page({ params }: { params: Promise<{ code: string }> }) {
  const { code } = await params;
  return <Currency key={code} code={code} />;
}
