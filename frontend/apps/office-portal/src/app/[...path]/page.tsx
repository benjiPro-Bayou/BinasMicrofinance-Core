import { notFound } from 'next/navigation';
import { findPlace, Note, PageHead } from '@binas/ui-web';
import { environment } from '../../environment';
import { shownMenus } from '../../menus';

type Props = { params: Promise<{ path: string[] }> };

async function find({ params }: Props) {
  const path = `/${(await params).path.join('/')}`;
  const place = findPlace(shownMenus(environment() === 'live'), path);
  return place?.page.path === path ? place.page : undefined;
}

export async function generateMetadata(props: Props) {
  return { title: (await find(props))?.name ?? 'Not found' };
}

/** Pages of the menu that are not built yet. A finished page has its own folder and is found before this one. */
export default async function Waiting(props: Props) {
  const page = await find(props);
  if (!page?.waits) notFound();
  return (
    <>
      <PageHead title={page.name} />
      <Note>This page is not built yet. It comes with: {page.waits}.</Note>
    </>
  );
}
