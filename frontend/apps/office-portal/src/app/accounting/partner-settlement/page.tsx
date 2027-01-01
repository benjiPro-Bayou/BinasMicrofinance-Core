import type { Metadata } from 'next';
import { PartnerSettlement } from './partner-settlement';

export const metadata: Metadata = { title: 'Partner settlement' };
export default function Page() {
  return <PartnerSettlement />;
}
