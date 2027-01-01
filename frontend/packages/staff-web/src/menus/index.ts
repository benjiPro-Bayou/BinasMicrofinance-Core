import { findPlace, type MenuPage, type MenuSection, type Workspace } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { iconOf } from './icons';
import first from './menus.gen.json';

type First = { menu: string; name: string; portal?: string; color?: string; work?: string; sections: { name: string; icon: string; pages: { screen: string; name: string; sees?: string[]; waits?: string }[] }[] };
/** The menus with which the portals begin, from contracts/menus/menus.json. `waits` names the piece of the plan that brings a page; the piece takes it away. */
const of = (portal: string): Workspace[] => (first as First[]).filter((m) => m.portal === portal).map((m) => ({
  id: m.menu, name: m.name, color: m.color!, work: m.work,
  sections: m.sections.map((s) => ({ name: s.name, icon: iconOf(s.icon), pages: s.pages.map(({ screen, name, sees, waits }) => ({ name, path: screen, sees, waits })) })),
}));

/** A web portal of the staff. All of them share one address and one sign in. */
export type PortalId = 'branch' | 'office';
export type Portal = { id: PortalId; name: string; base: string; menus: Workspace[] };
export const portals: Record<PortalId, Portal> = {
  branch: { id: 'branch', name: 'Branch portal', base: '/branch', menus: of('branch') },
  office: { id: 'office', name: 'Office portal', base: '/office', menus: of('office') },
};

export type MyMenus = Schemas['MyMenuList']['items'];
/** Where the teller fills in the form of a biller. */
export const billForm = (form: string) => `/teller/bills/form/${form}`;

/** The groups and pages of a menu that was published, in place of those with which the portal begins. What a page needs stays. */
function published(w: Workspace, mine?: MyMenus): Workspace {
  const menu = mine?.find((m) => m.menu === w.id);
  if (!menu) return w;
  const known = new Map(w.sections.flatMap((s) => s.pages).map((p) => [p.path, p]));
  const pageOf = (x: Schemas['MenuShown']): MenuPage[] => {
    const page = x.screen ? known.get(x.screen) : x.link ? { path: x.link } : x.form_id ? { path: billForm(x.form_id), sees: ['payments.payment.view'] } : undefined;
    return page ? [{ ...page, name: x.name, off: x.off }] : [];
  };
  return { ...w, sections: menu.items.map((g): MenuSection => ({ name: g.name, icon: iconOf(g.icon), pages: (g.items ?? []).flatMap(pageOf) })) };
}

/** Whether a rule of the menu keeps somebody from this page, or from one below it. */
export function isClosed(portal: PortalId, mine: MyMenus | undefined, path: string) {
  const place = findPlace(portals[portal].menus, path);
  return !!place && !!mine?.some((m) => m.menu === place.workspace.id && m.refused.includes(place.page.path));
}

/** Pages for everybody, such as the own requests, name no right and wait for nothing. Alone they are no reason to show a kind of work. */
const isWork = (p: MenuPage) => p.sees !== undefined || p.waits !== undefined;

/** The kinds of work in which somebody finds more than the pages for everybody. */
function withWork({ menus }: Portal, live: boolean, rights?: Record<string, unknown>, mine?: MyMenus) {
  return menus.map((was) => {
    const w = published(was, mine);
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
export const shownMenus = (portal: PortalId, live: boolean, rights?: Record<string, unknown>, mine?: MyMenus): Workspace[] =>
  withWork(portals[portal], live, rights, mine).filter((w, n) => w.work || n === 0).map((w) => w.shown);

/** The other portals, for the switch on top of the menu. Only those where this person has work. */
export const otherPortals = (portal: PortalId, live: boolean, rights?: Record<string, unknown>, mine?: MyMenus) =>
  Object.values(portals).filter((p) => p.id !== portal).map((p) => ({ ...p, menus: withWork(p, live, rights, mine).filter((w) => w.work).map((w) => w.shown) })).filter((p) => p.menus.length > 0);

/** The portal that has this page. The names of the kinds of work are different in all portals. */
export const portalOf = (path: string) => Object.values(portals).find((p) => p.menus.some((w) => path === `/${w.id}` || path.startsWith(`/${w.id}/`)));
