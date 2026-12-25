import type { Metadata } from 'next';
import { Cashiers } from './cashiers';

export const metadata: Metadata = { title: 'Cashiers' };
export default function Page() {
  return <Cashiers />;
}
