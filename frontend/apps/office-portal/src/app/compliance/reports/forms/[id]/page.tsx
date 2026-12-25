import type { Metadata } from 'next';
import { FormPage } from './form';

export const metadata: Metadata = { title: 'What the authority wants' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return <FormPage key={id} id={id} />;
}
