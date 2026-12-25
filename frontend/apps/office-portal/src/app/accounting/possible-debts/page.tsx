import type { Metadata } from 'next';
import { PossibleDebts } from './possible-debts';

export const metadata: Metadata = { title: 'Possible debts' };
export default function Page() { return <PossibleDebts />; }
