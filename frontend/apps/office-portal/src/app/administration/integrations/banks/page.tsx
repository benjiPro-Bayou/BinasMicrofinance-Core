import type { Metadata } from 'next';
import { Banks } from './banks';

export const metadata: Metadata = { title: 'Bank list' };
export default function Page() { return <Banks />; }
