import type { Metadata } from 'next';
import { Provisions } from './provisions';

export const metadata: Metadata = { title: 'Provisions' };
export default function Page() { return <Provisions />; }
