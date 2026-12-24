'use client';

import Link from 'next/link';
import { ArrowDownToLine, ArrowLeftRight, ArrowUpFromLine, Banknote, HandCoins, Receipt, type LucideIcon } from 'lucide-react';
import { Card, Chip, Note, PageHead, Tiles } from '@binas/ui-web';
import { core } from '@binas/staff-web/core';
import { useLoad } from '@binas/staff-web/data';
import { fullTime, Loaded } from '@binas/staff-web/parts';
import { usePortal } from '@binas/staff-web/portal';
import { stateOf } from '@binas/staff-web/requests';

const icons: Record<string, LucideIcon> = {
  '/teller/deposit': ArrowDownToLine, '/teller/withdrawal': ArrowUpFromLine, '/teller/loan-payment': HandCoins, '/teller/transfer': ArrowLeftRight, '/teller/bills': Receipt, '/teller/exchange': Banknote,
};

/** The first page of a teller. The drawer, the search of a client and the latest transactions come with the counter work. */
export function Home() {
  const pages = usePortal().menus.flatMap((w) => w.sections.flatMap((s) => s.pages));
  const tiles = pages.flatMap((p) => { const icon = icons[p.path]; return icon ? [{ icon, name: p.name, href: p.path, note: p.waits && 'Still to come' }] : []; });
  return (
    <>
      <PageHead title="My drawer" />
      <div className="home">
        {tiles.length > 0 ? <Card title="Serve a client"><Tiles items={tiles} /></Card> : <Note>The work at the counter is not open yet.</Note>}
        <div className="stack">
          {tiles.length > 0 && <Card title="Cash"><p className="soft">The cash in your drawer stands here as soon as tellers have a drawer.</p></Card>}
          <Mine />
        </div>
      </div>
    </>
  );
}

function Mine() {
  const mine = useLoad('mine', (signal) => core.GET('/requests', { params: { query: { list: 'mine', limit: 3 } }, signal }));
  return (
    <Card title="My requests" right={<Link href="/teller/to-check">All my requests</Link>}>
      <Loaded from={mine}>{({ items }) => items.length === 0 ? <p>You have not asked for anything yet.</p> : (
        <ul className="matters">{items.map((r) => {
          const [state, tone] = stateOf(r);
          return <li key={r.id}><Link href={`/teller/to-check/${r.id}`}><span><strong>{r.action_text}{r.name && `, ${r.name}`}</strong><small>{fullTime(r.asked_at)}</small></span><Chip tone={tone}>{state}</Chip></Link></li>;
        })}</ul>
      )}</Loaded>
    </Card>
  );
}
