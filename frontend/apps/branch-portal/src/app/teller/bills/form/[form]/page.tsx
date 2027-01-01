import type { Metadata } from 'next';
import { Pay } from '../../pay/pay';

export const metadata: Metadata = { title: 'Pay a bill' };
/** A form of a biller that stands in the menu as an item of its own. */
export default async function Page({ params }: { params: Promise<{ form: string }> }) { return <Pay form={(await params).form} />; }
