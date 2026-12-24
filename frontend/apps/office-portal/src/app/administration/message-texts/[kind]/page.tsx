import type { Metadata } from 'next';
import { MessageText } from './message-text';

export const metadata: Metadata = { title: 'Message text' };
export default async function Page({ params }: { params: Promise<{ kind: string }> }) {
  const { kind } = await params;
  return <MessageText key={kind} kind={kind} />;
}
