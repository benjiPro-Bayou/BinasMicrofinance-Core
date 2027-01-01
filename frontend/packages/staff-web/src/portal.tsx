'use client';

import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { createContext, useContext, type ReactNode } from 'react';
import type { Workspace } from '@binas/ui-web';
import { portalOf, type PortalId } from './menus';

/** Which portal this is, and the menus that this person sees in it. */
const Context = createContext<{ id: PortalId; menus: Workspace[] } | undefined>(undefined);
export const PortalProvider = Context.Provider;
export function usePortal() {
  const portal = useContext(Context);
  if (!portal) throw new Error('outside of a portal');
  return portal;
}

/** Opens a page of the menus, also when it is in another portal. */
export function useGo() {
  const { id } = usePortal();
  const router = useRouter();
  return (path: string) => {
    const other = portalOf(path);
    if (other && other.id !== id) location.assign(other.base + path);
    else router.push(path);
  };
}

/** A link to a page of the menus, also when it is in another portal. */
export function PortalLink({ href, children }: { href: string; children: ReactNode }) {
  const other = portalOf(href);
  return other && other.id !== usePortal().id ? <a href={other.base + href}>{children}</a> : <Link href={href}>{children}</Link>;
}

const key = (id: PortalId) => `binas-${id}-work`;
export const keepWork = (id: PortalId, work: string) => localStorage.setItem(key(id), work);
export const lastWork = (id: PortalId) => localStorage.getItem(key(id));
