import React, { useCallback, useEffect, useRef, useState } from 'react';
import { View } from 'react-native';
import { useFocusEffect, useIsFocused } from '@react-navigation/native';
import { currentLanguage, t } from '@binas/languages';
import { Button, Buttons, Card, FullScreen, Group, H, IconGrid, Note, P, Row, Screen, Switch, Txt, color, type IconName } from '@binas/ui-mobile';
import { useMine } from '../../data/mine';
import type { MiniApp, MiniApps as List, MiniAppOpened, PayQuestion, Receipt } from '../../data/server';
import { mine } from '../../data/session';
import { showBanner } from '../../data/store';
import { useGo, useParams, type Go } from '../../navigation/go';
import { useAccounts } from '../accounts/cards';
import { failed, loaded } from '../loaded';
import { usePayer } from '../pay/parts';
import { useWork, why } from '../say';
import { Frame } from './frame';
import { onPaid, originOf, wants, type Told } from './say';

const pictures: Record<string, IconName> = { Car: 'car', ShoppingBag: 'shopping-bag', Package: 'package', Gift: 'hand-heart', HeartPulse: 'heart-pulse', BookOpen: 'book-open', GraduationCap: 'graduation-cap', Plane: 'map-pin', Tv: 'tv', House: 'house', Lightbulb: 'lightbulb', Droplets: 'droplets', Receipt: 'receipt' };
const iconOf = (a: MiniApp): IconName => pictures[a.icon] ?? 'layout-grid';
const asked = { name: () => t('Your name'), phone: () => t('Your phone number') };

/** The mini apps that are on now. What is turned off is gone within half a minute. */
export function useMiniApps() {
  const page = useMine<List>(`/mini-apps?language=${currentLanguage()}`);
  const here = useIsFocused();
  const { again } = page;
  useEffect(() => {
    if (!here) return;
    const clock = setInterval(() => void again(), 30_000);
    return () => clearInterval(clock);
  }, [here, again]);
  return page;
}
const open = (go: Go, a: MiniApp) => (a.decided ? go.to('MiniApp', { app: a }) : go.to('MiniAppAsks', { app: a }));

export function MiniApps() {
  const go = useGo();
  const page = useMiniApps();
  return (
    <Screen title={t('Mini apps')} onBack={go.back}>
      {loaded(page, ({ items }) => (items.length ? (
        <>
          <IconGrid cols={3} cells={items.map((a) => ({ icon: iconOf(a), label: a.name, onPress: () => open(go, a) }))} />
          <P>{t('Other companies make these apps. You pay on our own page with your PIN. They never see your PIN or what you have.')}</P>
          <H>{t('What they know')}</H>
          <Group>{items.map((a) => <Row key={a.id} icon={iconOf(a)} title={a.company} sub={a.shares.map((s) => asked[s]()).join(', ') || t('Nothing about you')} onPress={a.asks.length ? () => go.to('MiniAppAsks', { app: a, change: true }) : undefined} />)}</Group>
        </>
      ) : <P center>{t('There are no mini apps at the moment.')}</P>))}
    </Screen>
  );
}

/** What the company may know. Nothing goes to it before the client said it here. */
export function MiniAppAsks() {
  const go = useGo();
  const { app: a, change } = useParams('MiniAppAsks');
  const [shares, setShares] = useState(a.shares);
  const w = useWork();
  return (
    <Screen title={a.name} onBack={go.back}>
      <Card style={{ gap: 8 }}><Txt w="semi" size={17}>{t('{company} makes this app', { company: a.company })}</Txt>{a.text ? <Txt size={15} c={color.sub}>{a.text}</Txt> : null}</Card>
      <H>{t('The company asks for this')}</H>
      <Card style={{ gap: 6 }}>{a.asks.map((x) => (
        <View key={x} style={{ flexDirection: 'row', alignItems: 'center', gap: 14, minHeight: 56 }}>
          <View style={{ flex: 1 }}><Txt w="semi" size={15.5}>{asked[x]()}</Txt></View>
          <Switch label={asked[x]()} value={shares.includes(x)} onChange={(on) => setShares(on ? [...shares, x] : shares.filter((y) => y !== x))} />
        </View>
      ))}</Card>
      <Note>{t('You can open it without this, and change it later. It never gets your PIN, what you have, or which phone you use.')}</Note>
      {failed(w.error)}
      <Buttons>{change
        ? <Button label={w.busy ? t('One moment') : t('Save')} disabled={w.busy} onPress={() => w.run(async () => { await mine('POST', `/mini-apps/${a.id}/shares`, { shares }); go.back(); })} />
        : <Button label={t('Open {name}', { name: a.name })} onPress={() => go.swap('MiniApp', { app: a, shares })} />}</Buttons>
    </Screen>
  );
}

export function MiniApp() {
  const go = useGo();
  const { app: a, shares } = useParams('MiniApp');
  const list = useMiniApps();
  const accounts = useAccounts();
  const payer = usePayer();
  const [address, setAddress] = useState('');
  const [off, setOff] = useState(false);
  const [wait, setWait] = useState<{ order: string; id?: string }>();
  const w = useWork();
  const tell = useRef<(x: Told) => void>(undefined);
  const say = (order: string, state: Told['state']) => tell.current?.({ type: 'paid', order, state });
  const { run } = w;
  const begins = useCallback(() => run(async () => { setAddress((await mine<MiniAppOpened>('POST', `/mini-apps/${a.id}/open`, { language: currentLanguage(), shares })).address); }), [a.id, shares, run]);
  const began = useRef(false);
  useEffect(() => { if (!began.current) { began.current = true; void begins(); } }, [begins]);
  const gone = off || (!!list.data && !list.data.items.some((x) => x.id === a.id));
  useEffect(() => { if (gone) setOff(true); }, [gone]);

  // A payment began here. Our own page comes over this one, and the company hears only what came of it.
  useEffect(() => onPaid(({ order, id }) => setWait({ order, id })), []);
  const now = useRef(wait);
  now.current = wait;
  useFocusEffect(useCallback(() => { // back without a payment
    const late = setTimeout(() => { const x = now.current; if (x && !x.id) { say(x.order, 'closed'); setWait(undefined); } }, 300);
    return () => clearTimeout(late);
  }, []));
  useEffect(() => {
    if (!wait?.id) return;
    const { order, id } = wait;
    let looks = 0;
    let clock: ReturnType<typeof setTimeout>;
    const look = async () => {
      const r = await mine<Receipt>('GET', `/payments/${id}`).catch(() => undefined);
      if (r && r.state !== 'checking') { say(order, r.state === 'paid' ? 'paid' : 'refused'); showBanner(r.state === 'paid' ? t('Paid') : t('Not paid'), a.company, r.state === 'paid' ? 'check' : 'alert-triangle'); setWait(undefined); return; }
      if (!looks++) say(order, 'checking');
      if (looks < 40) clock = setTimeout(() => void look(), 3000);
    };
    void look();
    return () => clearTimeout(clock);
  }, [wait, a.company]);

  const hears = (text: unknown) => {
    const order = wants(text);
    const from = payer.from ?? payer.can[0];
    if (!order || wait || w.busy || gone) return;
    if (!from) { w.setError(t('No card can pay. Look under My cards whether payments are on.')); say(order, 'closed'); return; }
    void w.run(async () => {
      try {
        const q = await mine<PayQuestion>('POST', '/pay/ask', { kind: 'bill', account_id: from.id, app_id: a.id, number: order });
        setWait({ order });
        go.to('Confirm', { q, category: q.category, order });
      } catch (e) { say(order, 'refused'); w.setError(why(e)); }
    });
  };
  return (
    <FullScreen title={a.name} onBack={go.back}>
      {gone ? <View style={{ padding: 16, gap: 16 }}><Note kind="warn">{t('This mini app is switched off now.')}</Note><Button label={t('Back')} onPress={go.back} /></View> : (
        <>
          {w.error || accounts.error ? <View style={{ padding: 12 }}><Note kind="bad" action={address ? t('Close') : t('Try again')} onAction={() => (address ? w.setError('') : void begins())}>{w.error || accounts.error}</Note></View> : null}
          {address ? <View style={{ flex: 1 }}><Frame address={address} origin={originOf(address)} name={a.name} onSay={hears} tell={tell} /></View> : w.error ? null : <View style={{ padding: 24 }}><P center>{t('One moment')}</P></View>}
        </>
      )}
    </FullScreen>
  );
}
