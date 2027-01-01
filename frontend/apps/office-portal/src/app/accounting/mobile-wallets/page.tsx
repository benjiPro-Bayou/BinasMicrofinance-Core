import type { Metadata } from 'next';
import { Wallets } from './wallets';

export const metadata: Metadata = { title: 'Mobile wallets' };
export default function Page() { return <Wallets />; }
