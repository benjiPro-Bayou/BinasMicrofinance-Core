import type { Metadata } from 'next';
import { OneForm } from '../../../../../shared/menus/forms';

export const metadata: Metadata = { title: 'Form of a biller' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) { return <OneForm id={(await params).id} />; }
