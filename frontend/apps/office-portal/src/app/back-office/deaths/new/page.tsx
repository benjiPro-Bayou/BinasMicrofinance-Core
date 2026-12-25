import type { Metadata } from 'next';
import { NewDeath } from '../../../../shared/deaths/form';

export const metadata: Metadata = { title: 'Death of a client' };
export default function Page() {
  return <NewDeath />;
}
