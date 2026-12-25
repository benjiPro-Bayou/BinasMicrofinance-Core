import type { Metadata } from 'next';
import { GroupPage } from '../../../../shared/groups/group';

export const metadata: Metadata = { title: 'Center' };
export default async function Page({ params, searchParams }: { params: Promise<{ id: string }>; searchParams: Promise<{ day?: string }> }) {
  const [{ id }, { day }] = await Promise.all([params, searchParams]);
  return <GroupPage key={id} id={id} day={day} />;
}
