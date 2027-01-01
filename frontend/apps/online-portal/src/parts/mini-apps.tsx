'use client';

import { useCallback, useEffect, useRef, useState } from 'react';
import { amountText, originOf, wants, type MiniApp, type MiniAppOpened, type MiniApps as Shown, type PayQuestion, type Receipt, type Told } from '@binas/client-parts';
import { currentLanguage, t } from '@binas/languages';
import { Button, Card, CheckField, Note } from '@binas/ui-web';
import { iconOf } from '@binas/ui-web/icons';
import { useAccounts, usePayers } from '../shared/accounts';
import { Box, empty, Failed, Form, List, loaded, Page, Send, useMine, useWork } from '../shared/kit';
import { mine } from '../shared/state';
import { Confirm } from './payments';

const asked = { name: () => t('Your name'), phone: () => t('Your phone number') };
type Open = { app: MiniApp; /** The client chooses what the company may know. */ asks?: 'open' | 'change'; shares?: MiniApp['shares'] };

/** The mini apps that are on now. What is turned off is gone within half a minute. */
export function MiniApps() {
  const page = useMine<Shown>(`/mini-apps?language=${currentLanguage()}`);
  const { again } = page;
  const [open, setOpen] = useState<Open>();
  useEffect(() => { const clock = setInterval(() => void again(), 30_000); return () => clearInterval(clock); }, [again]);
  if (open && !open.asks) return <Page title={open.app.name}><MiniAppPage key={open.app.id} app={open.app} shares={open.shares} gone={!!page.data && !page.data.items.some((x) => x.id === open.app.id)} onBack={() => setOpen(undefined)} /></Page>;
  return (
    <Page title={t('Mini apps')}>
      <p>{t('Other companies make these apps. You pay on our own page. They never see your codes or what you have.')}</p>
      {loaded(page, ({ items }) => (items.length ? (
        <div className="beside">
          <Card><List label={t('Mini apps')} items={items.map((a) => ({ key: a.id, icon: iconOf(a.icon), title: a.name, sub: a.text, onClick: () => setOpen({ app: a, asks: a.decided ? undefined : 'open' }) }))} /></Card>
          <Card title={t('What they know')}><List items={items.map((a) => ({ key: a.id, title: a.company, sub: a.shares.map((s) => asked[s]()).join(', ') || t('Nothing about you'), onClick: a.asks.length ? () => setOpen({ app: a, asks: 'change' }) : undefined }))} /></Card>
        </div>
      ) : empty(t('There are no mini apps at the moment.'))))}
      {open?.asks && <Asks of={open} onClose={() => setOpen(undefined)} done={async (shares) => { if (open.asks === 'open') setOpen({ app: open.app, shares }); else { await again(); setOpen(undefined); } }} />}
    </Page>
  );
}

/** What the company may know. Nothing goes to it before the client said it here. */
function Asks({ of: { app: a, asks }, done, onClose }: { of: Open; done: (shares: MiniApp['shares']) => Promise<void>; onClose: () => void }) {
  const [shares, setShares] = useState(a.shares);
  const w = useWork();
  return (
    <Box title={a.name} onClose={onClose}>
      <p><strong>{t('{company} makes this app', { company: a.company })}</strong></p>
      <Form label={a.name} onSend={() => w.run(async () => { if (asks === 'change') await mine('POST', `/mini-apps/${a.id}/shares`, { shares }); await done(shares); })}>
        <h3>{t('The company asks for this')}</h3>
        {a.asks.map((x) => <CheckField key={x} label={asked[x]()} checked={shares.includes(x)} onChange={(e) => setShares(e.target.checked ? [...shares, x] : shares.filter((y) => y !== x))} />)}
        <Note>{t('You can open it without this, and change it later. It never gets your codes or what you have.')}</Note>
        <Failed text={w.error} />
        <Send label={asks === 'change' ? t('Save') : t('Open {name}', { name: a.name })} busy={w.busy} />
      </Form>
    </Box>
  );
}

function MiniAppPage({ app: a, shares, gone: notShown, onBack }: { app: MiniApp; shares?: MiniApp['shares']; gone: boolean; onBack: () => void }) {
  const accounts = useAccounts();
  const { usual, can } = usePayers();
  const [address, setAddress] = useState('');
  const [off, setOff] = useState(false);
  const [pays, setPays] = useState<{ order: string; q: PayQuestion }>();
  const [wait, setWait] = useState<{ order: string; id: string }>();
  const [told, setTold] = useState<Receipt>();
  const w = useWork();
  const frame = useRef<HTMLIFrameElement>(null);
  const origin = originOf(address);
  const gone = off || notShown;
  useEffect(() => { if (notShown) setOff(true); }, [notShown]);

  const { run } = w;
  const begins = useCallback(() => run(async () => setAddress((await mine<MiniAppOpened>('POST', `/mini-apps/${a.id}/open`, { language: currentLanguage(), shares })).address)), [a.id, shares]); // eslint-disable-line react-hooks/exhaustive-deps
  const began = useRef(false);
  useEffect(() => { if (!began.current) { began.current = true; void begins(); } }, [begins]);

  const say = (order: string, state: Told['state']) => frame.current?.contentWindow?.postMessage(JSON.stringify({ type: 'paid', order, state } satisfies Told), origin);
  const hears = (text: unknown) => {
    const order = wants(text);
    const from = usual ?? can[0];
    if (!order || pays || wait || w.busy || gone) return;
    if (!from) { w.setError(t('No account can pay. Look under "How accounts show" whether payments are on.')); say(order, 'closed'); return; }
    setTold(undefined);
    void w.run(async () => {
      try { setPays({ order, q: await mine<PayQuestion>('POST', '/pay/ask', { kind: 'bill', account_id: from.id, app_id: a.id, number: order }) }); } catch (e) { say(order, 'refused'); throw e; }
    });
  };
  const now = useRef(hears);
  now.current = hears;
  useEffect(() => {
    if (!origin) return;
    const listen = (e: MessageEvent) => { if (e.origin === origin && e.source === frame.current?.contentWindow) now.current(e.data); };
    addEventListener('message', listen);
    return () => removeEventListener('message', listen);
  }, [origin]);
  // The company hears only what came of the payment.
  useEffect(() => {
    if (!wait) return;
    const { order, id } = wait;
    let looks = 0;
    let clock: ReturnType<typeof setTimeout>;
    const look = async () => {
      const r = await mine<Receipt>('GET', `/payments/${id}`).catch(() => undefined);
      if (r && r.state !== 'checking') { say(order, r.state === 'paid' ? 'paid' : 'refused'); setTold(r); setWait(undefined); return; }
      if (!looks++) say(order, 'checking');
      if (looks < 40) clock = setTimeout(() => void look(), 3000); else setWait(undefined);
    };
    void look();
    return () => clearTimeout(clock);
  }, [wait]); // eslint-disable-line react-hooks/exhaustive-deps

  if (gone) return <><Note tone="wait">{t('This mini app is switched off now.')}</Note><p><Button onClick={onBack}>{t('Back')}</Button></p></>;
  return (
    <>
      <div className="row"><Button onClick={onBack}>{t('Back')}</Button><span className="soft">{t('{company} makes this app', { company: a.company })}</span></div>
      <Failed text={w.error || accounts.accounts.error} />
      {!address && (w.error ? <p><Button onClick={() => void begins()}>{t('Try again')}</Button></p> : <p role="status" className="soft">{t('One moment')}</p>)}
      {wait && <Note tone="wait">{t('We are checking this payment. Please do not pay again.')}</Note>}
      {told && <Note tone={told.state === 'paid' ? 'good' : 'bad'}>{told.state === 'paid' ? t('Paid') : t('Not paid')}: {told.currency} {amountText(told.amount)}, {a.company}</Note>}
      {/* The page of the company stays open behind our own page, so nothing of the order is lost. */}
      {pays && <Confirm question={pays.q} onBack={() => { say(pays.order, 'closed'); setPays(undefined); }} onPaid={(r) => { setWait({ order: pays.order, id: r.id }); setPays(undefined); }} />}
      {address && <iframe ref={frame} src={address} title={a.name} hidden={!!pays} className="company-page" sandbox="allow-scripts allow-forms allow-same-origin" referrerPolicy="no-referrer" />}
    </>
  );
}
