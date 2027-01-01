import type { Metadata } from 'next';
import { Aliases } from '../../../shared/aliases/list';

export const metadata: Metadata = { title: 'Alias' };
export default function Page() { return <Aliases />; }
