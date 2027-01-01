import type { Metadata } from 'next';
import { PartnerChoice } from './partner-choice';

export const metadata: Metadata = { title: 'Partner choice' };
export default function Page() { return <PartnerChoice />; }
