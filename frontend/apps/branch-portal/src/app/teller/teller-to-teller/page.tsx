import type { Metadata } from 'next';
import { TellerToTeller } from './teller-to-teller';

export const metadata: Metadata = { title: 'Teller to teller' };
export default function Page() {
  return <TellerToTeller />;
}
