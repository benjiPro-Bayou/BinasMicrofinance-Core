import type { MenuPage, Workspace } from '@binas/ui-web';
import { branch } from './branch';
import { office } from './office';

/** A web portal of the staff. All of them share one address and one sign in. */
export type PortalId = 'branch' | 'office';
export type Portal = { id: PortalId; name: string; base: string; menus: Workspace[] };
export const portals: Record<PortalId, Portal> = {
  branch: { id: 'branch', name: 'Branch portal', base: '/branch', menus: branch },
  office: { id: 'office', name: 'Office portal', base: '/office', menus: office },
};

/** Pages for everybody, such as the own requests, name no right and wait for nothing. Alone they are no reason to show a kind of work. */
const isWork = (p: MenuPage) => p.sees !== undefined || p.waits !== undefined;

/** The kinds of work in which somebody finds more than the pages for everybody. */
function withWork({ menus }: Portal, live: boolean, rights?: Record<string, unknown>) {
  return menus.map((w) => {
    const sections = w.sections.flatMap((s) => {
      const pages = s.pages.filter((p) => !(live && p.waits) && (!rights || !p.sees || p.sees.some((action) => action in rights)));
      return pages.length ? [{ ...s, pages }] : [];
    });
    return { shown: { ...w, sections }, work: sections.some((s) => s.pages.some(isWork)) };
  });
}

/**
 * In live only finished pages are shown; the other copies show what is still to come. With rights, a page is shown to those who may see something on it.
 * Everybody has own requests, so the first kind of work of a portal is always there.
 */
export const shownMenus = (portal: PortalId, live: boolean, rights?: Record<string, unknown>): Workspace[] =>
  withWork(portals[portal], live, rights).filter((w, n) => w.work || n === 0).map((w) => w.shown);

/** The other portals, for the switch on top of the menu. Only those where this person has work. */
export const otherPortals = (portal: PortalId, live: boolean, rights?: Record<string, unknown>) =>
  Object.values(portals).filter((p) => p.id !== portal).map((p) => ({ ...p, menus: withWork(p, live, rights).filter((w) => w.work).map((w) => w.shown) })).filter((p) => p.menus.length > 0);

/** The portal that has this page. The names of the kinds of work are different in all portals. */
export const portalOf = (path: string) => Object.values(portals).find((p) => p.menus.some((w) => path === `/${w.id}` || path.startsWith(`/${w.id}/`)));
