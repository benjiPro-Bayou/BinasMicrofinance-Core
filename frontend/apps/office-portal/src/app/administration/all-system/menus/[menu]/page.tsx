import type { Metadata } from 'next';
import { Editor } from '../../../../../shared/menus/editor';
import type { Name } from '../../../../../shared/menus/words';

export const metadata: Metadata = { title: 'Menu' };
export default async function Page({ params }: { params: Promise<{ menu: string }> }) { return <Editor menu={(await params).menu as Name} />; }
