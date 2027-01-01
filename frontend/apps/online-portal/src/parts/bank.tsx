'use client';

import Link from 'next/link';
import { usePathname } from 'next/navigation';
import { useEffect, useRef, useState, type ReactNode } from 'react';
import { Bell, ChevronDown, Eye, EyeOff, House, LogOut, Menu as MenuIcon, X } from 'lucide-react';
import type { Inbox, Menu } from '@binas/client-parts';
import { t } from '@binas/languages';
import { Logo, Note } from '@binas/ui-web';
import { iconOf } from '@binas/ui-web/icons';
import { loaded, Page, useMine, why } from '../shared/kit';
import { allowed, grouped, type Entry } from '../shared/menu';
import { begin, getState, set, signOut, useBank } from '../shared/state';
import { Account, Accounts, Activity, Cards, Charges } from './accounts';
import { Aliases } from './alias';
import { Calculator, Apply, ProductPage, Requests } from './apply';
import { BillForm, Bills } from './bills';
import { Budget } from './budgets';
import { Gate, Language } from './gate';
import { Branches, Help, Messages, Surveys } from './help';
import { Home } from './home';
import { Guarantees, Loan, Loans, QuickLoans, Wallet } from './loans';
import { MiniApps } from './mini-apps';
import { Payments, ReceiptPage, Receivers } from './payments';
import { MyData, Phones, Profile } from './profile';
import { Repeating, SendBank, SendOwn, SendPerson } from './send';
import { Statements, YearPage } from './statements';

const pages: [RegExp, (id: string) => ReactNode][] = [
  [/^\/$/, () => <Home />], [/^\/accounts$/, () => <Accounts />], [/^\/accounts\/([0-9a-f-]{36})$/, (id) => <Account key={id} id={id} />], [/^\/activity$/, () => <Activity />], [/^\/statements$/, () => <Statements />], [/^\/year$/, () => <YearPage />], [/^\/charges$/, () => <Charges />], [/^\/budgets$/, () => <Budget />], [/^\/cards$/, () => <Cards />],
  [/^\/send$/, () => <SendPerson />], [/^\/send\/own$/, () => <SendOwn />], [/^\/send\/bank$/, () => <SendBank />], [/^\/repeating$/, () => <Repeating />], [/^\/receivers$/, () => <Receivers />], [/^\/payments$/, () => <Payments />], [/^\/payments\/([0-9a-f-]{36})$/, (id) => <ReceiptPage key={id} id={id} />], [/^\/alias$/, () => <Aliases />],
  [/^\/bills$/, () => <Bills />], [/^\/bills\/form\/([0-9a-f-]{36})$/, (id) => <BillForm key={id} id={id} />], [/^\/mini-apps$/, () => <MiniApps />],
  [/^\/loans$/, () => <Loans />], [/^\/loans\/([0-9a-f-]{36})$/, (id) => <Loan key={id} id={id} />], [/^\/quick-loans$/, () => <QuickLoans />], [/^\/guarantees$/, () => <Guarantees />],
  [/^\/apply\/(loan|savings|deposit|shares)$/, (id) => <Apply key={id} what={id as 'loan'} />], [/^\/apply\/product\/([0-9a-f-]{36})$/, (id) => <ProductPage key={id} id={id} />], [/^\/calculator$/, () => <Calculator />], [/^\/wallet$/, () => <Wallet />], [/^\/requests$/, () => <Requests />],
  [/^\/messages$/, () => <Messages />], [/^\/surveys$/, () => <Surveys />], [/^\/help$/, () => <Help />], [/^\/branches$/, () => <Branches />], [/^\/my-data$/, () => <MyData />], [/^\/phones$/, () => <Phones />], [/^\/profile$/, () => <Profile />],
];

/** The whole of online banking. Nothing of it is made at the server, because only the browser knows who is there. */
export function Bank() {
  const s = useBank();
  const [failed, setFailed] = useState('');
  const open = () => { setFailed(''); begin().catch((e) => setFailed(why(e))); };
  useEffect(open, []);
  useEffect(() => { document.documentElement.lang = s.language; }, [s.language]);
  useIdle(s.me?.idle_seconds);
  if (!s.ready) return <div className="gate-form stack" style={{ margin: '20vh auto', padding: 16 }}>{failed ? <Note tone="bad">{failed} <button type="button" className="text-button" onClick={open}>{t('Try again')}</button></Note> : <p role="status" className="soft">{t('One moment')}</p>}</div>;
  return s.me ? <Frame key={s.language} /> : <Gate key={s.language} />;
}

/** Who does nothing is signed out a little before the server does it. */
function useIdle(seconds?: number) {
  useEffect(() => {
    if (!seconds) return;
    let last = Date.now();
    const touched = () => { last = Date.now(); };
    const clock = setInterval(() => { if (Date.now() - last > Math.max(5, seconds - 15) * 1000) void signOut('idle'); }, 2000);
    const signs = ['pointerdown', 'keydown', 'scroll'] as const;
    signs.forEach((x) => addEventListener(x, touched, { passive: true }));
    return () => { clearInterval(clock); signs.forEach((x) => removeEventListener(x, touched)); };
  }, [seconds]);
}

const initials = (name: string) => name.split(/\s+/).slice(0, 2).map((x) => x[0]).join('').toUpperCase();
/** A page of ours, one of another site in a new tab, or only its name while it is off. */
const To = ({ of, className, current }: { of: Entry; className?: string; current?: boolean }) => {
  const inside = <>{of.name}{of.off && <small>{of.off}</small>}</>;
  if (of.off) return <span className={className} title={of.off}>{inside}</span>;
  return of.link ? <a className={className} href={of.link} target="_blank" rel="noopener noreferrer">{inside}</a> : <Link className={className} href={of.path!} aria-current={current ? 'page' : undefined}>{inside}</Link>;
};

function Frame() {
  const { start, me, hide, language } = useBank();
  const path = usePathname();
  const menu = useMine<Menu>(`/menu?language=${language}`);
  const box = useMine<Inbox>('/inbox');
  const [open, setOpen] = useState(false);
  const [opened, setOpened] = useState('');
  const tabs = useRef<HTMLElement>(null);
  const groups = menu.data ? grouped(menu.data) : [];
  const at = groups.flatMap((g) => g.items.map((e) => ({ g, e }))).filter(({ e }) => e.path && (path === e.path || path.startsWith(`${e.path}/`))).sort((a, b) => b.e.path!.length - a.e.path!.length)[0];
  useEffect(() => {
    setOpen(false);
    setOpened(at?.g.key ?? '');
    window.scrollTo(0, 0);
    const on = tabs.current?.querySelector<HTMLElement>('[aria-current]');
    if (on && tabs.current) tabs.current.scrollLeft = on.offsetLeft - 60;
  }, [path, at?.g.key]);
  const found = pages.map(([address, page]) => { const m = address.exec(path); return m && { show: () => page(m[1] ?? '') }; }).find((x) => x);
  const flips = () => set({ hide: !getState().hide });
  return (
    <div className="shell">
      <a className="skip" href="#content">{t('Go to the page')}</a>
      <aside className={`side${open ? ' open' : ''}`} id="menu">
        <div className="brand">
          {start?.logo ? <img src={start.logo} alt="" /> : <Logo />}
          <div><strong>{start?.name}</strong><span>{t('Online banking')}</span></div>
          <button type="button" className="icon-button small-only" aria-label={t('Close menu')} onClick={() => setOpen(false)}><X size={22} aria-hidden /></button>
        </div>
        <nav aria-label={t('Menu')}>
          <div className="side-group"><Link href="/" className={`side-link${path === '/' ? ' on' : ''}`} aria-current={path === '/' ? 'page' : undefined}><House size={20} aria-hidden />{t('Overview')}</Link></div>
          {groups.map((g) => {
            const Icon = iconOf(g.icon);
            const current = at?.g.key === g.key;
            const first = g.items.find((e) => !e.off) ?? g.items[0]!;
            const inside = <><Icon size={20} aria-hidden />{g.name}</>;
            const many = g.items.length > 1;
            return (
              <div key={g.key} className={`side-group${current ? ' current' : ''}`}>
                {first.off ? <span className={`side-link${many ? ' wide-only' : ''}`} title={first.off}>{inside}</span> : first.link ? <a className={`side-link${many ? ' wide-only' : ''}`} href={first.link} target="_blank" rel="noopener noreferrer">{inside}</a> : <Link href={first.path!} className={`side-link${current ? ' on' : ''}${many ? ' wide-only' : ''}`} aria-current={current || undefined}>{inside}</Link>}
                {many && (
                  <>
                    <button type="button" className={`side-link small-only${current ? ' on' : ''}`} aria-expanded={opened === g.key} onClick={() => setOpened(opened === g.key ? '' : g.key)}>{inside}<span className="chevron"><ChevronDown size={18} aria-hidden /></span></button>
                    <div className={`fly${opened === g.key ? ' open' : ''}`}>{g.items.map((e) => <To key={e.key} of={e} className="menu-link" current={e === at?.e} />)}</div>
                  </>
                )}
              </div>
            );
          })}
        </nav>
      </aside>
      {open && <button type="button" className="shade" aria-label={t('Close menu')} onClick={() => setOpen(false)} />}
      <div className="content">
        {start?.test && <div className="copy-mark">{t('This is a test copy. Nothing here is real money.')}</div>}
        <header className="top">
          <button type="button" className="icon-button small-only" aria-label={t('Menu')} aria-expanded={open} aria-controls="menu" onClick={() => setOpen(true)}><MenuIcon size={23} aria-hidden /></button>
          <strong className="top-title">{t('Online banking')}</strong>
          <div className="top-right">
            <span className="wide-only"><Language plain /></span>
            <button type="button" className="icon-button" aria-label={hide ? t('Show amounts') : t('Hide amounts')} aria-pressed={hide} onClick={flips}>{hide ? <EyeOff size={20} aria-hidden /> : <Eye size={20} aria-hidden />}</button>
            {menu.data && allowed(menu.data, '/messages') && <Link href="/messages" className="icon-button" aria-label={box.data?.unread ? t('Messages, {n} new', { n: box.data.unread }) : t('Messages')}><Bell size={20} aria-hidden />{!!box.data?.unread && <span className="dot" aria-hidden>{box.data.unread > 99 ? '99+' : box.data.unread}</span>}</Link>}
            <Link href="/profile" className="person" aria-label={t('Profile and safety')}><span className="avatar">{initials(me!.name)}</span><span>{me!.name}<small>{t('Profile and safety')}</small></span></Link>
            <button type="button" className="icon-button" aria-label={t('Sign out')} onClick={() => void signOut()}><LogOut size={20} aria-hidden /></button>
          </div>
        </header>
        {at && at.g.items.length > 1 && <nav className="page-tabs" aria-label={at.g.name} ref={tabs}>{at.g.items.filter((e) => !e.off).map((e) => <To key={e.key} of={e} current={e === at.e} />)}</nav>}
        <main className="main" id="content">
          {loaded(menu, (m) => (!found ? <Page title={t('This page is not there')}><p><Link href="/">{t('Overview')}</Link></p></Page> : allowed(m, path) ? found.show() : <Page title={t('Not possible now')}><Note tone="wait">{t('This service is switched off in online banking. Your branch can tell you more.')}</Note><p><Link href="/">{t('Overview')}</Link></p></Page>))}
        </main>
      </div>
    </div>
  );
}
