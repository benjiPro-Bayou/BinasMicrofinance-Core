'use client';

import Link from 'next/link';
import { usePathname } from 'next/navigation';
import { useEffect, useRef, useState, type ComponentProps, type CSSProperties, type ReactNode } from 'react';
import { Bell, Check, ChevronDown, ChevronsUpDown, Menu, Search, X } from 'lucide-react';
import { fullDay } from '@binas/format';
import { findPlace, isOutside, searchMenu, startOf, type FindRecords, type FoundRecords, type Workspace } from './menu';
import { useDismiss, usePick } from './hooks';
import { Logo } from './parts';

export type Brand = { name: string; logo?: string };
export type Person = { name: string; role: string };

/** Another portal under the same address and the same sign in. */
export type OtherPortal = { name: string; base: string; menus: Workspace[] };

type Props = {
  portal: string;
  brand: Brand;
  workspaces: Workspace[];
  others?: OtherPortal[];
  person?: Person;
  businessDate?: string;
  /** Shown on top of every page of a copy that is not live. */
  copy?: string;
  /** Finds more than pages with the search on top. */
  find?: FindRecords;
  unread?: number;
  children: ReactNode;
};

const initials = (name: string) => name.split(/\s+/).slice(0, 2).map((x) => x[0]).join('').toUpperCase();

export function Shell({ portal, brand, workspaces, others = [], person, businessDate, copy, find, unread = 0, children }: Props) {
  const path = usePathname();
  const place = findPlace(workspaces, path);
  const workspace = place?.workspace ?? workspaces.find((w) => path.startsWith(`/${w.id}`)) ?? workspaces[0];
  const [menu, setMenu] = useState(false);
  const [finding, setFinding] = useState(false);
  const [opened, setOpened] = useState<string>();
  const tabs = useRef<HTMLElement>(null);

  // A new page closes what lies over it and shows its own tab.
  useEffect(() => {
    setMenu(false);
    setFinding(false);
    setOpened(place?.section.name);
    const on = tabs.current?.querySelector<HTMLElement>('[aria-current]');
    if (on && tabs.current) tabs.current.scrollLeft = on.offsetLeft - 60;
  }, [path, place?.section.name]);
  useEffect(() => {
    if (!menu) return;
    const close = (e: KeyboardEvent) => e.key === 'Escape' && setMenu(false);
    addEventListener('keydown', close);
    return () => removeEventListener('keydown', close);
  }, [menu]);

  if (!workspace) return children;
  const pages = place?.section.pages ?? [];
  return (
    <div className="shell" style={{ '--main': workspace.color } as CSSProperties}>
      <a className="skip" href="#content">Go to the page</a>
      <aside className={`side${menu ? ' open' : ''}`} id="menu">
        <div className="brand">
          {brand.logo ? <img src={brand.logo} alt="" /> : <Logo />}
          <div>
            <strong>{brand.name}</strong>
            <span>{portal}</span>
          </div>
          <button type="button" className="icon-button small-only" aria-label="Close menu" onClick={() => setMenu(false)}>
            <X size={22} aria-hidden />
          </button>
        </div>
        {(workspaces.length > 1 || others.length > 0) && <Switch portal={portal} workspaces={workspaces} current={workspace} others={others} />}
        <nav aria-label={workspace.name}>
          {workspace.sections.map((section) => {
            const { name, icon: Icon, pages: [first, ...more] } = section;
            if (!first) return null;
            const current = place?.section === section;
            const badge = section.pages.reduce((n, p) => n + (p.badge ?? 0), 0);
            const inside = (
              <>
                <Icon size={20} aria-hidden />
                {name}
                {badge > 0 && <span className="badge" aria-label={`${badge} waiting`}>{badge}</span>}
              </>
            );
            return (
              <div key={name} className={`side-group${current ? ' current' : ''}`}>
                <To href={first.path} className={`side-link${current ? ' on' : ''}${more.length ? ' wide-only' : ''}`} aria-current={current || undefined}>
                  {inside}
                </To>
                {more.length > 0 && (
                  <>
                    <button type="button" className={`side-link small-only${current ? ' on' : ''}`} aria-expanded={opened === name}
                      onClick={() => setOpened(opened === name ? undefined : name)}>
                      {inside}
                      <span className="chevron"><ChevronDown size={18} aria-hidden /></span>
                    </button>
                    <div className={`fly${opened === name ? ' open' : ''}`}>
                      {section.pages.map((p) => (
                        <To key={p.path} href={p.path} className="menu-link" aria-current={p === place?.page ? 'page' : undefined}>
                          {p.name === 'All' ? `All ${name.toLowerCase()}` : p.name}{p.off && <small>{p.off}</small>}
                        </To>
                      ))}
                    </div>
                  </>
                )}
              </div>
            );
          })}
        </nav>
      </aside>
      {menu && <button type="button" className="shade" aria-label="Close menu" onClick={() => setMenu(false)} />}
      <div className="content">
        {copy && <div className="copy-mark">{copy}</div>}
        <header className="top">
          <button type="button" className="icon-button small-only" aria-label="Menu" aria-expanded={menu} aria-controls="menu" onClick={() => setMenu(true)}>
            <Menu size={23} aria-hidden />
          </button>
          <strong className="top-title">{workspace.name}</strong>
          <FindBox workspaces={workspaces} open={finding} find={find} />
          <button type="button" className="icon-button small-only" aria-label="Search" aria-expanded={finding} onClick={() => setFinding(!finding)}>
            <Search size={21} aria-hidden />
          </button>
          <div className="top-right">
            {businessDate && <span className="soft wide-only">Business date <strong style={{ color: 'var(--ink)' }}>{fullDay(businessDate)}</strong></span>}
            {person ? (
              <>
                <Link href={`/${workspace.id}/notifications`} className="icon-button" aria-label={unread ? `Notifications, ${unread} new` : 'Notifications'}>
                  <Bell size={20} aria-hidden />
                  {unread > 0 && <span className="dot" aria-hidden>{unread > 99 ? '99+' : unread}</span>}
                </Link>
                <Link href={`/${workspace.id}/profile`} className="person" aria-label="My profile">
                  <span className="avatar">{initials(person.name)}</span>
                  <span>{person.name}<small>{person.role}</small></span>
                </Link>
              </>
            ) : (
              <span className="chip off">Not signed in</span>
            )}
          </div>
        </header>
        {pages.length > 1 && (
          <nav className="page-tabs" aria-label={place!.section.name} ref={tabs}>
            {pages.map((p) => (
              <To key={p.path} href={p.path} aria-current={p === place!.page ? 'page' : undefined} title={p.off}>
                {p.name}
                {p.badge ? <b>{p.badge}</b> : p.off ? <small className="chip off">Off</small> : null}
              </To>
            ))}
          </nav>
        )}
        <main className="main" id="content">{children}</main>
      </div>
    </div>
  );
}

/** A page of ours, or one outside in a new tab that hears nothing of this one. */
const To = ({ href, ...rest }: { href: string } & Omit<ComponentProps<'a'>, 'href' | 'ref'>) =>
  isOutside(href) ? <a href={href} target="_blank" rel="noopener noreferrer" {...rest} /> : <Link href={href} {...rest} />;

/** Changes the kind of work, also to one of another portal. That one is an own program, so its page is loaded as a whole. */
function Switch({ portal, workspaces, current, others }: { portal: string; workspaces: Workspace[]; current: Workspace; others: OtherPortal[] }) {
  const [open, setOpen] = useState(false);
  const box = useDismiss<HTMLDivElement>(() => setOpen(false));
  return (
    <div className="switch" ref={box}>
      <button type="button" aria-expanded={open} aria-label={`${current.name}, change workspace`} onClick={() => setOpen(!open)}>
        {current.name}
        <ChevronsUpDown size={18} aria-hidden />
      </button>
      {open && (
        <div className="menu">
          {others.length > 0 && <p className="menu-title">{portal}</p>}
          {workspaces.map((w) => {
            const first = startOf(w);
            return first && (
              <Link key={w.id} href={first} className="menu-link" aria-current={w === current || undefined} onClick={() => setOpen(false)}>
                {w.name}
                {w === current && <Check size={18} aria-hidden />}
              </Link>
            );
          })}
          {others.map((o) => (
            <div key={o.base} role="group" aria-label={o.name}>
              <p className="menu-title">{o.name}</p>
              {o.menus.map((w) => {
                const first = startOf(w);
                return first && <a key={w.id} href={o.base + first} className="menu-link">{w.name}</a>;
              })}
            </div>
          ))}
        </div>
      )}
    </div>
  );
}

function FindBox({ workspaces, open, find }: { workspaces: Workspace[]; open: boolean; find?: FindRecords }) {
  const [text, setText] = useState('');
  const input = useRef<HTMLInputElement>(null);
  const pages = searchMenu(workspaces, text);
  const wanted = find && text.trim().length > 1 ? text.trim() : '';
  const records = useRecords(wanted, find);
  const count = pages.length + (records?.items.length ?? 0);
  const pick = usePick(count, (i) => {
    input.current?.form?.querySelectorAll<HTMLAnchorElement>('a')[i]?.click();
  });
  const close = () => { setText(''); pick.reset(); };
  const box = useDismiss<HTMLFormElement>(close);
  useEffect(() => { if (open) input.current?.focus(); }, [open]);
  const what = find ? 'Search clients, accounts and the menu' : 'Search the menu';
  const line = (words: string) => <p className="table-message" role="option" aria-selected={false}>{words}</p>;
  return (
    <form className={`find${open ? ' open' : ''}`} role="search" ref={box} onSubmit={(e) => e.preventDefault()}>
      <label className="with-icon">
        <span className="vh">{what}</span>
        <Search size={18} aria-hidden />
        <input ref={input} type="search" className="input" autoComplete="off" placeholder={what} value={text}
          role="combobox" aria-expanded={text !== ''} aria-controls="found" aria-activedescendant={pick.at >= 0 ? `found-${pick.at}` : undefined}
          onChange={(e) => { setText(e.target.value); pick.reset(); }} onKeyDown={pick.onKeyDown} />
      </label>
      {text.trim() && (
        <div className="menu" id="found" role="listbox" aria-label="Found">
          {pages.map((r, i) => (
            <To key={r.path} id={`found-${i}`} role="option" aria-selected={i === pick.at} href={r.path} className="menu-link" onClick={close}>
              {r.name}
              <small>{r.where}</small>
            </To>
          ))}
          {!!records?.items.length && (
            <div role="group" aria-label="Clients and groups">
              <p className="menu-title" aria-hidden>Clients and groups</p>
              {records.items.map((r, n) => {
                const i = pages.length + n;
                const of = { id: `found-${i}`, role: 'option', 'aria-selected': i === pick.at, className: 'menu-link', onClick: close, children: <>{r.name}<small>{r.where}</small></> } as const;
                return r.base ? <a key={r.path} href={r.base + r.path} {...of} /> : <Link key={r.path} href={r.path} {...of} />;
              })}
            </div>
          )}
          {records?.more && line('There are more. Write more letters or a whole number.')}
          {wanted && !records ? line('Looking for clients') : records?.failed ? line('Clients cannot be searched at this moment.') : count === 0 && line('Nothing found. Try another word.')}
        </div>
      )}
    </form>
  );
}

/** What belongs to this text. Asks when somebody stops typing. */
function useRecords(text: string, find?: FindRecords) {
  const [found, setFound] = useState<FoundRecords & { text: string; failed?: boolean }>();
  useEffect(() => {
    if (!find || !text) return;
    const stop = new AbortController();
    const done = (answer: FoundRecords, failed?: boolean) => { if (!stop.signal.aborted) setFound({ ...answer, text, failed }); };
    const wait = setTimeout(() => void find(text, stop.signal).then(done, () => done({ items: [], more: false }, true)), 250);
    return () => { clearTimeout(wait); stop.abort(); };
  }, [text, find]);
  return text && found?.text === text ? found : undefined;
}
