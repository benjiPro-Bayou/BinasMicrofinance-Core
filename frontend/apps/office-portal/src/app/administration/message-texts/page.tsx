import type { Metadata } from 'next';
import { MessageTexts } from './message-texts';

export const metadata: Metadata = { title: 'Message texts' };
export default function Page() {
  return <MessageTexts />;
}
