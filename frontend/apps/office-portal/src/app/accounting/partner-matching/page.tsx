import type { Metadata } from 'next';
import { PartnerMatching } from './partner-matching';

export const metadata: Metadata = { title: 'Partner matching' };
export default function Page() { return <PartnerMatching />; }
