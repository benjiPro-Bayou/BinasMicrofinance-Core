import type { Metadata } from 'next';
import { NewPartner } from './new-partner';

export const metadata: Metadata = { title: 'New partner' };
export default function Page() { return <NewPartner />; }
