'use client';

import Link from 'next/link';
import { ArrowDownToLine, ArrowLeftRight, ArrowUpFromLine, Banknote, Coins, HandCoins, Moon, Receipt, Undo2, Wallet, type LucideIcon } from 'lucide-react';
import { Button, ButtonLink, Card, Chip, Details, Fields, Note, PageHead, SelectField, TextField, Tiles } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount, money, typed } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { useFresh, useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { Form, fullTime, Loaded } from '@binas/staff-web/parts';
import { usePortal } from '@binas/staff-web/portal';
import { stateOf } from '@binas/staff-web/requests';
import { useMyDrawer } from '../../shared/cash/data';
import { CurrencyField } from '../../shared/cash/notes';
import { receiptPage } from '../../shared/counter/data';
import { Payments } from '../../shared/counter/payments';

const icons: Record<string, LucideIcon> = {
  '/teller/deposit': ArrowDownToLine, '/teller/withdrawal': ArrowUpFromLine, '/teller/loan-payment': HandCoins, '/teller/transfer': ArrowLeftRight, '/teller/new-savings': Wallet, '/teller/returned-cheques': Undo2, '/teller/bills': Receipt, '/teller/exchange': Banknote,
};

/** The first page of a teller. */
export function Home() {
  const pages = usePortal().menus.flatMap((w) => w.sections.flatMap((s) => s.pages));
  const tiles = pages.flatMap((p) => { const icon = icons[p.path]; return icon ? [{ icon, name: p.name, href: p.path, note: p.waits && 'Still to come' }] : []; });
  return useRights().sees('cash.counter.view') ? <AtTheDrawer tiles={tiles} /> : (
    <>
      <PageHead title="My drawer" />
      <div className="home">
        <Note>You have no right for the counter. An administrator can give it to your role.</Note>
        <div className="stack"><Mine /></div>
      </div>
    </>
  );
}

function AtTheDrawer({ tiles }: { tiles: Parameters<typeof Tiles>[0]['items'] }) {
  const mine = useMyDrawer();
  const turn = mine.data?.turn;
  const { sees } = useRights();
  const last = useLoad<Schemas['CounterPaymentList']>(`last ${turn?.id}`, async (signal) => (turn && sees('counter.payment.view') ? core.GET('/counter/payments', { params: { query: { mine: true, from: turn.date, limit: 6 } }, signal }) : {}));
  useFresh(last.again);
  return (
    <>
      <PageHead title="My drawer" crumb={turn && `${turn.drawer.name}, ${turn.office.name}`}>
        {turn && <><ButtonLink icon={Coins} href="/teller/cash-count">Count cash</ButtonLink><ButtonLink icon={Moon} href="/teller/end-of-day">End of day</ButtonLink></>}
      </PageHead>
      {mine.data?.moves.some((m) => m.to_me) && <Note tone="wait">Cash is on its way to you. <Link href="/teller/to-accept">Count and accept it</Link>.</Note>}
      <div className="home">
        <div className="stack">
          {tiles.length > 0 && <Card title="Serve a client"><Tiles items={tiles} /></Card>}
          {turn && last.data && <><h2>Latest payments</h2><Payments short label="Latest payments" from={last} page={receiptPage} empty="You served nobody yet today." /></>}
        </div>
        <div className="stack">
          <Loaded from={mine}>{(m) => m.turn ? <Now turn={m.turn} /> : <Open mine={m} />}</Loaded>
          <Mine />
        </div>
      </div>
    </>
  );
}

function Now({ turn }: { turn: Schemas['CashTurn'] }) {
  return (
    <Card title="Cash in the drawer" right={<Chip tone="good">Open</Chip>}>
      {turn.cash.length === 0 && <p>There is no cash in it yet.</p>}
      {turn.cash.map((c) => (
        <div key={c.currency} className="stack">
          <p className="figure"><strong className="num">{money(c)}</strong></p>
          {c.over && <Note tone="wait">This is more than may lie in the drawer. Bring cash to the vault.</Note>}
          <Details items={[
            ['In today', amount(c.in)], ['Out today', amount(c.out)],
            ...(c.most ? [['At most in the drawer', amount(c.most)] as [string, string]] : []),
            ...(/[1-9]/.test(c.held) ? [['On its way to somebody', amount(c.held)] as [string, string]] : []),
          ]} />
        </div>
      ))}
      <p className="soft">Open since {fullTime(turn.opened_at)}</p>
      <div className="row"><ButtonLink href="/teller/vault-requests">Ask the vault</ButtonLink><ButtonLink href="/teller/teller-to-teller">Teller to teller</ButtonLink></div>
    </Card>
  );
}

const right = 'cash.counter.open';
function Open({ mine: { drawers, currencies, day_closed } }: { mine: Schemas['MyDrawer'] }) {
  const { f, set } = useForm({ drawer_id: drawers[0]?.id ?? '', cash: [] as Schemas['CashAsk'][] }, right);
  const saving = useSaving();
  if (day_closed) return <Card title="Open the drawer"><Note>Your office has closed this day. You can open the drawer on the next business day.</Note></Card>;
  if (drawers.length === 0) return <Card title="Open the drawer"><Note>Nobody gave you a drawer for today. Ask your supervisor.</Note></Card>;
  const change = (n: number, to: Partial<Schemas['CashAsk']>) => set('cash', f.cash.map((c, i) => (i === n ? { ...c, ...to } : c)));
  const free = currencies.filter((c) => !f.cash.some((x) => x.currency === c.code));
  return (
    <Form right={right} title="Open the drawer" saving={saving} fields={f.cash.flatMap((_, n) => [`cash.${n}.amount`])} onSave={async () => {
      const body = { drawer_id: f.drawer_id, cash: f.cash.map((c) => ({ ...c, amount: typed(c.amount) })) };
      await saving.save(body, (header) => core.POST('/my-drawer/open', { params: { header }, body }));
    }}>
      <Fields><SelectField label="Drawer" value={f.drawer_id} onChange={(e) => set('drawer_id', e.target.value)} options={drawers.map((d) => ({ value: d.id, name: d.name }))} /></Fields>
      {f.cash.map((c, n) => (
        <div key={n} className="entry-line">
          <CurrencyField currencies={currencies} value={c.currency} onChange={(currency) => change(n, { currency })} />
          <TextField label="Cash from the vault" inputMode="decimal" value={c.amount} onChange={(e) => change(n, { amount: e.target.value })} problem={saving.at(`cash.${n}.amount`)} />
          <Button onClick={() => set('cash', f.cash.filter((_, i) => i !== n))}>Take out</Button>
        </div>
      ))}
      {free[0] && <div className="row"><Button onClick={() => set('cash', [...f.cash, { currency: free[0]!.code, amount: '' }])}>{f.cash.length ? 'One more currency' : 'Ask for cash from the vault'}</Button></div>}
      <p className="soft">After the approval you count the cash and accept it.</p>
    </Form>
  );
}

function Mine() {
  const mine = useLoad('mine', (signal) => core.GET('/requests', { params: { query: { list: 'mine', limit: 3 } }, signal }));
  useFresh(mine.again);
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
