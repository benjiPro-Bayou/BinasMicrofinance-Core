import type { Metadata } from 'next';
import { NewDebt } from './new-debt';

export const metadata: Metadata = { title: 'New possible debt' };
export default function Page() { return <NewDebt />; }
