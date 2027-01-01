import type { Metadata } from 'next';
import { Menus } from '../../../../shared/menus/list';

export const metadata: Metadata = { title: 'Menus' };
export default function Page() { return <Menus />; }
