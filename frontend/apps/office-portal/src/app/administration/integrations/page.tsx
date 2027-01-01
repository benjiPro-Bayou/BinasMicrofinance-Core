import type { Metadata } from 'next';
import { Integrations } from './integrations';

export const metadata: Metadata = { title: 'Partner integrations' };
export default function Page() { return <Integrations />; }
