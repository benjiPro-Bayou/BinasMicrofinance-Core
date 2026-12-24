import type { Metadata } from 'next';
import { notFound } from 'next/navigation';
import { kindsOf } from '../../../../../../shared/settings/kinds';
import { NewSetting, Setting } from '../../../../../../shared/settings/setting';

export const metadata: Metadata = { title: 'All system' };
export default async function Page({ params }: { params: Promise<{ kind: string; id: string }> }) {
  const { kind, id } = await params;
  if (!kindsOf('form').includes(kind)) notFound();
  return id === 'new' ? <NewSetting key={kind} kind={kind} /> : <Setting key={id} kind={kind} id={id} />;
}
