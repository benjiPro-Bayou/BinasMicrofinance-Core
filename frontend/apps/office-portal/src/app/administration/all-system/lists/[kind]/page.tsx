import type { Metadata } from 'next';
import { notFound } from 'next/navigation';
import { kinds, kindsOf } from '../../../../../shared/settings/kinds';
import { SettingLists } from '../../../../../shared/settings/setting';

export const metadata: Metadata = { title: 'All system' };
export default async function Page({ params }: { params: Promise<{ kind: string }> }) {
  const { kind } = await params;
  if (!kindsOf('form').includes(kind)) notFound();
  return <SettingLists title={kinds[kind]![1]} crumb="All system" of={[kind]} />;
}
