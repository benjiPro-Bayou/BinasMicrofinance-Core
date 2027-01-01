import type { Metadata } from 'next';
import { MoveClients } from './move-clients';

export const metadata: Metadata = { title: 'Move clients' };
export default function Page() {
  return <MoveClients />;
}
