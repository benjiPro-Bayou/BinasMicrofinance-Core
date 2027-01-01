import type { LucideIcon } from 'lucide-react';

/** A page of a menu. `path` starts with the workspace, for example "/administration/offices". */
export type MenuPage = {
  name: string;
  /** Or the whole address of a page outside, with https. */
  path: string;
  badge?: number;
  /** Set while the page is not built: what it waits for. */
  waits?: string;
  /** Why it cannot be used now, for example because a partner does not work. */
  off?: string;
  /** Actions of the core; one of them is enough to show the page. */
  sees?: string[];
};
/** One line of the side menu. Its pages are tabs at the top of the page. */
export type MenuSection = { name: string; icon: LucideIcon; pages: MenuPage[] };
/** One kind of work, such as Accounting, with its own color. `work` is an action of whoever does this kind of work. */
export type Workspace = { id: string; name: string; color: string; work?: string; sections: MenuSection[] };

export const isOutside = (path: string) => path.startsWith('https://');

export type Place = { workspace: Workspace; section: MenuSection; page: MenuPage };

/** Finds the page an address belongs to: "/administration/offices/new" belongs to "/administration/offices". */
export function findPlace(workspaces: Workspace[], path: string): Place | undefined {
  let best: Place | undefined;
  for (const workspace of workspaces)
    for (const section of workspace.sections)
      for (const page of section.pages)
        if ((path === page.path || path.startsWith(`${page.path}/`)) && page.path.length > (best?.page.path.length ?? 0))
          best = { workspace, section, page };
  return best;
}

/** Where a kind of work begins: with its first page that is built. */
export function startOf({ sections }: Workspace): string | undefined {
  const pages = sections.flatMap((s) => s.pages).filter((p) => !isOutside(p.path));
  return (pages.find((p) => !p.waits) ?? pages[0])?.path;
}

/** The kind of work that opens for somebody: what they do, before what they only look at. */
export const ownWork = (workspaces: Workspace[], makes: (action: string) => boolean, sees: (action: string) => boolean) =>
  workspaces.find((w) => w.work && makes(w.work)) ?? workspaces.find((w) => w.work && sees(w.work)) ?? workspaces[0];

export type Found = { name: string; where: string; path: string };
/** Records behind the search on top, such as clients. `base` is the address of another portal that has the page. */
export type FoundRecords = { items: (Found & { base?: string })[]; more: boolean };
export type FindRecords = (text: string, signal: AbortSignal) => Promise<FoundRecords>;

const plain = (text: string) => text.toLowerCase().normalize('NFD').replace(/\p{M}/gu, '');

/** Searches the menus. Every word must be there; names that start with the text come first. */
export function searchMenu(workspaces: Workspace[], text: string, most = 8): Found[] {
  const words = plain(text).split(/\s+/).filter(Boolean);
  if (words.length === 0) return [];
  const found: Found[] = [];
  for (const workspace of workspaces)
    for (const section of workspace.sections)
      for (const page of section.pages) {
        const name = page.name === 'All' ? `All ${section.name.toLowerCase()}` : page.name;
        const where = section.pages.length > 1 ? `${workspace.name}, ${section.name}` : workspace.name;
        const all = plain(`${name} ${where}`);
        if (words.every((word) => all.includes(word))) found.push({ name, where, path: page.path });
      }
  const first = words[0]!;
  return found.sort((a, b) => Number(plain(b.name).startsWith(first)) - Number(plain(a.name).startsWith(first))).slice(0, most);
}
