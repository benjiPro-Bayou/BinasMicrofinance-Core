import type { Metadata } from 'next';
import { ExternalServices } from './external-services';

export const metadata: Metadata = { title: 'External services' };
export default function Page() {
  return <ExternalServices />;
}
