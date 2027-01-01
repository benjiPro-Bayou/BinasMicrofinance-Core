import type { Metadata } from 'next';
import { MiniApps } from './mini-apps';

export const metadata: Metadata = { title: 'Mini apps' };
export default function Page() { return <MiniApps />; }
