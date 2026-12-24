import React, { useEffect, useState } from 'react';
import { ScrollView, View, useWindowDimensions } from 'react-native';
import Animated, { Extrapolation, interpolate, useAnimatedScrollHandler, useAnimatedStyle, useSharedValue, type SharedValue } from 'react-native-reanimated';
import { fullDay, inCurrency, money, shortDay, signed } from '@binas/format';
import { Bar, BarButton, Bead, Button, Card, Chip, isLight, DOTS, Eye, Figure, Group, H, Icon, IconGrid, MoneyTxt, P, Panel, Ring, Row, Screen, Search, Tabs, Tap, TextLink, Txt, color, tick, type Cell, type IconName } from '@binas/ui-mobile';
import { CLIENT } from '../../data/client';
import { CATEGORIES, MINI_APPS, TODAY, type AccountId } from '../../data/sample';
import { budget, budgetTotals, cartSum, nameOf, nextPayment, totalMoney, useSeen, useStore, accountOf } from '../../data/store';
import { useGo } from '../../navigation/go';
import type { Routes } from '../../navigation/routes';
import { AccountTile, openAccount } from '../accounts/AccountTile';
import { openMini } from '../miniapps/pages';

const initials = (name: string) => name.split(' ').map((x) => x[0]).slice(0, 2).join('').toUpperCase();
const greeting = () => { const h = new Date().getHours(); return h < 12 ? 'Good morning' : h < 17 ? 'Good afternoon' : 'Good evening'; };
const STEP = 284;

function Slide({ i, x, children }: { i: number; x: SharedValue<number>; children: React.ReactNode }) {
  const a = useAnimatedStyle(() => {
    const at = x.value / STEP - i;
    return { transform: [{ scale: interpolate(at, [-1, 0, 1], [0.94, 1, 0.94], Extrapolation.CLAMP) }], opacity: interpolate(at, [-2, -1, 0, 1], [0.7, 0.9, 1, 0.6], Extrapolation.CLAMP) };
  });
  return <Animated.View style={a}>{children}</Animated.View>;
}
function Dot({ i, x }: { i: number; x: SharedValue<number> }) {
  const a = useAnimatedStyle(() => { const d = Math.min(1, Math.abs(x.value / STEP - i)); return { width: 18 - 12 * d, opacity: 1 - 0.6 * d }; });
  return <Animated.View style={[{ height: 6, borderRadius: 3, backgroundColor: color.gold }, a]} />;
}
function Carousel({ ids }: { ids: AccountId[] }) {
  const go = useGo();
  const { width } = useWindowDimensions();
  const x = useSharedValue(0);
  // Two cards fit on the screen. The others come a moment later, so that Home opens at once.
  const [all, setAll] = useState(false);
  useEffect(() => { const t = setTimeout(() => setAll(true), 600); return () => clearTimeout(t); }, []);
  const onScroll = useAnimatedScrollHandler((e) => { x.value = e.contentOffset.x; });
  return (
    <View style={{ gap: 12 }}>
      <Animated.ScrollView horizontal onScroll={onScroll} scrollEventThrottle={16} snapToInterval={STEP} decelerationRate="fast" showsHorizontalScrollIndicator={false} style={{ marginHorizontal: -20 }} contentContainerStyle={{ paddingLeft: 20, paddingRight: Math.max(20, width - 292), gap: 12 }} accessibilityLabel="My accounts">
        {ids.slice(0, all ? ids.length : 2).map((id, i) => <Slide key={id} i={i} x={x}><AccountTile id={id} onPress={() => openAccount(go, id)} /></Slide>)}
      </Animated.ScrollView>
      <View style={{ flexDirection: 'row', justifyContent: 'center', gap: 6 }}>{ids.map((id, i) => <Dot key={id} i={i} x={x} />)}</View>
    </View>
  );
}
const Round = ({ icon, label, onPress }: { icon: IconName; label: string; onPress: () => void }) => (
  <Tap onPress={onPress} label={label} to={0.9} style={{ flex: 1, alignItems: 'center', gap: 8 }}>
    <View style={[{ width: 56, height: 56, borderRadius: 28, alignItems: 'center', justifyContent: 'center' }, isLight() ? { width: 50, height: 50, borderRadius: 15, backgroundColor: color.tint } : { borderWidth: 1, borderColor: 'rgba(235,217,176,0.6)', backgroundColor: 'rgba(255,255,255,0.09)' }]}><Icon name={icon} size={31} tone={isLight() ? 'blue' : 'onDark'} /></View>
    <Txt size={13.5} w="medium" c={isLight() ? color.ink : color.white}>{label}</Txt>
  </Tap>
);
const People = () => {
  const go = useGo();
  const people = useStore((s) => s.people);
  const one = (key: string, inner: React.ReactNode, label: string, press: () => void) => <Tap key={key} onPress={press} label={label} to={0.92} style={{ width: 74, alignItems: 'center', gap: 7 }}><Ring>{inner}</Ring><Txt size={13.5} w="medium" numberOfLines={1}>{label}</Txt></Tap>;
  return (
    <ScrollView horizontal showsHorizontalScrollIndicator={false} style={{ marginHorizontal: -18 }} contentContainerStyle={{ paddingHorizontal: 10, gap: 8 }}>
      {people.map((p) => one(p.id, initials(p.name), p.name.split(' ')[0]!, () => go.to('Send', { person: p.id })))}
      {one('new', <Icon name="plus" size={24} />, 'New', () => go.to('PersonNew'))}
    </ScrollView>
  );
};

export function Home() {
  const go = useGo();
  const s = useStore((x) => x);
  const { seen, flip } = useSeen();
  const next = nextPayment(s);
  const b = budgetTotals(s);
  const full = CATEGORIES.filter((c) => ['full', 'over'].includes(budget(s, c.id).level)).map((c) => c.name);
  const near = CATEGORIES.filter((c) => budget(s, c.id).level === 'near').map((c) => c.name);
  const say = (names: string[], end: string) => (names.length ? `${names.join(' and ')} ${names.length > 1 ? 'are' : 'is'} ${end}. ` : '');
  const unread = s.notices.filter((n) => n.unread).length;
  const minis: Cell[] = ['Ride', 'Shop', 'Food', 'Tickets', 'Hotel', 'Pharmacy', 'Books'].map((n) => { const m = MINI_APPS.find((x) => x.name === n)!; return { icon: m.icon, label: n, app: m.tint, onPress: () => openMini(go, n) }; });
  const latest = s.lines.filter((l) => l.account !== 'loan' && l.account !== 'dep').slice(0, 5);
  return (
    <Screen tabs deco="rosette" hero={
      <View style={{ gap: 18 }}>
        <View style={{ flexDirection: 'row', alignItems: 'center', gap: 12 }}>
          <Tap onPress={() => go.to('Profile')} label="My profile" to={0.92}><Ring size={46} dark>{initials(s.name)}</Ring></Tap>
          <View style={{ flex: 1 }}><Txt size={13.5} c={color.onDark}>{greeting()}</Txt><Txt size={17.5} w="medium" c={color.white} numberOfLines={1}>{s.name}</Txt></View>
          <View style={{ flexDirection: 'row', marginRight: -8 }}><BarButton icon="qr-code" label="My QR code" onPress={() => go.to('Qr')} /><BarButton icon="bell" label="Notifications" badge={unread} onPress={() => go.to('Notifications')} /></View>
        </View>
        <View style={{ flexDirection: 'row', alignItems: 'flex-end' }}>
          <View style={{ flex: 1, gap: 2 }}><Txt size={14} c={color.onDark}>You have, ETB</Txt><MoneyTxt w="display" size={41} c={color.white} value={totalMoney(s)} hidden={!seen('total')} /></View>
          <Eye on={seen('total')} of="the total" tone="onDark" size={29} box={48} onPress={() => flip('total')} />
        </View>
        <Carousel ids={s.order.filter((id) => !s.hidden.includes(id))} />
      </View>
    } quick={
      <View style={{ flexDirection: 'row' }}>
        <Round icon="send" label="Send" onPress={() => go.to('Send')} /><Round icon="hand-coins" label="Pay loan" onPress={() => go.to(next ? 'Repay' : 'Loan')} /><Round icon="scan-line" label="Scan" onPress={() => go.to('Scan')} /><Round icon="receipt" label="Bills" onPress={() => go.to('Bills')} />
      </View>
    }>
      <H more="See all" onMore={() => go.main('MiniApps')}>Mini apps</H>
      <IconGrid cells={[...minis, { icon: 'layout-grid', label: 'All', onPress: () => go.main('MiniApps') }]} />
      {next ? (
        <Card style={{ gap: 14 }}>
          <View style={{ flexDirection: 'row', alignItems: 'center', gap: 12 }}><View style={{ flex: 1 }}><Txt size={14} c={color.sub}>{`Loan payment, ${shortDay(next.day)}`}</Txt><Txt w="display" size={26}>{money(next.amount)}</Txt></View><View style={{ width: 118 }}><Button label="Pay now" onPress={() => go.to('Repay')} /></View></View>
          <View style={{ flexDirection: 'row', gap: 4 }}>{Array.from({ length: 12 }, (_, i) => <View key={i} style={{ flex: 1, height: 4, borderRadius: 2, backgroundColor: i < s.loanPaid ? color.deep : color.line }} />)}</View>
          <Txt size={13.5} c={color.sub}>{`${s.loanPaid} of 12 payments done`}</Txt>
        </Card>
      ) : null}
      <Tap onPress={() => go.to('Budget')} label="December budget" to={0.985}>
        <Card style={{ gap: 14 }}>
          <View style={{ flexDirection: 'row', alignItems: 'center', gap: 13 }}><Bead icon="gauge" size={48} /><View style={{ flex: 1 }}><Txt w="semi">December budget</Txt><Txt size={13.5} nums c={color.sub}>{b.limit >= b.spent ? `${money(b.limit - b.spent)} left of ${money(b.limit)}` : `${money(b.spent - b.limit)} over ${money(b.limit)}`}</Txt></View><Txt size={14.5} w="semi">{`${b.limit ? Math.round((b.spent / b.limit) * 100) : 0}% used`}</Txt></View>
          <Bar value={b.limit ? b.spent / b.limit : 0} />
          {full.length || near.length ? <View style={{ flexDirection: 'row', gap: 10, alignItems: 'center' }}><Icon name="bell" size={22} /><Txt size={14} c={color.warn} style={{ flex: 1 }}>{(say(full, 'used up') + say(near, 'close to the limit')).trim()}</Txt></View> : null}
        </Card>
      </Tap>
      <H more="All people" onMore={() => go.to('People')}>Send again</H>
      <People />
      <H more="See all" onMore={() => go.to('Activity')} eye={<Eye on={seen('latest')} of="the latest amounts" onPress={() => flip('latest')} />}>Latest</H>
      <Group>{latest.map((l) => <Row key={l.id} icon={l.icon} title={l.title} sub={`${l.day === TODAY ? 'Today' : fullDay(l.day)}, ${nameOf(s, l.account)}`} value={seen('latest') ? signed(l.amount) : DOTS} valueColor={l.amount > 0 && seen('latest') ? color.good : undefined} chip={l.hold ? ['wait', 'On hold'] : undefined} onPress={() => go.to('Line', { id: l.id })} />)}</Group>
    </Screen>
  );
}

export function Accounts() {
  const go = useGo();
  const s = useStore((x) => x);
  const [tab, setTab] = useState<'all' | 'sav' | 'loan' | 'share'>('all');
  const { seen, flip } = useSeen();
  const next = nextPayment(s);
  const all = tab === 'all';
  const row = (id: AccountId, sub: string) => <Row key={id} icon={({ loan: 'hand-coins', dep: 'lock-keyhole', sch: 'calendar', usd: 'banknote', sha: 'pie-chart' } as Partial<Record<AccountId, IconName>>)[id] ?? 'piggy-bank'} title={nameOf(s, id)} sub={sub} amount={seen(id) ? inCurrency(s.balances[id], accountOf(id).currency) : DOTS} right={<Eye on={seen(id)} of={`the amount of ${nameOf(s, id)}`} onPress={() => flip(id)} />} onPress={() => (id === 'day' || id === 'sav' || id === 'biz' || id === 'usd' ? go.to('Account', { id }) : openAccount(go, id))} />;
  const loans = <Group>{row('loan', next ? `Next ${money(next.amount)} on ${shortDay(next.day)}` : 'Paid back')}</Group>;
  const shares = <Group>{row('sha', '100.00 each')}</Group>;
  return (
    <Screen tabs title="Accounts" actions={[{ icon: 'plus', label: 'Open or apply', onPress: () => go.to('Apply') }]} hero={<Figure label="You have" eye={<Eye on={seen('total')} of="the total" tone="onDark" onPress={() => flip('total')} />} value={<MoneyTxt w="display" size={42} c={color.white} value={totalMoney(s)} hidden={!seen('total')} />} facts={[['You owe', seen('loan') ? money(s.balances.loan) : DOTS], ['Next payment', next ? shortDay(next.day) : 'None']]} />}>
      <Tabs value={tab} onChange={setTab} items={[['all', 'All'], ['sav', 'Savings'], ['loan', 'Loans'], ['share', 'Shares']]} />
      <Panel id={tab}>
        {all ? <Group><Row icon="wallet-cards" title="My cards" sub="Default card, names and order" onPress={() => go.to('Cards')} /><Row icon="file-text" title="Mini statement" sub="One account, from a date to a date" onPress={() => go.to('Statement')} /></Group> : null}
        {all || tab === 'sav' ? <>{all ? <H>Savings</H> : null}<Group>{row('day', 'Voluntary savings, 000000826')}{row('sav', '000000812')}{row('biz', 'Voluntary savings, 000000839')}{row('usd', '000000844')}{row('dep', 'Until 1 Sep 2027')}{row('sch', '500,000.00 a month')}</Group></> : null}
        {all || tab === 'loan' ? <>{all ? <H>Loans</H> : null}{loans}</> : null}
        {all || tab === 'share' ? <>{all ? <H>Shares</H> : null}{shares}</> : null}
        {tab === 'sav' ? <Button label="Open an account" onPress={() => go.to('Apply')} /> : null}
        {tab === 'loan' ? <><H>Finished</H><Group><Row icon="hand-coins" title="Small business loan" sub="000000302" chip={['info', 'Closed']} /></Group><Button label="Ask for a loan" onPress={() => go.to('LoanNew')} /><Button kind="plain" icon="calculator" label="Loan calculator" onPress={() => go.to('Calculator')} /></> : null}
        {tab === 'share' ? <Button label="Buy shares" onPress={() => go.to('SharesNew')} /> : null}
        {all ? <View><P>Only accounts with you as the one owner show here.</P><TextLink onPress={() => go.to('NoApp')}>Joint or company account?</TextLink></View> : null}
      </Panel>
    </Screen>
  );
}

export function Pay() {
  const go = useGo();
  const people = useStore((s) => s.people);
  const [q, setQ] = useState('');
  const found = q.trim() ? people.filter((p) => `${p.name} ${p.number}`.toLowerCase().includes(q.trim().toLowerCase())) : null;
  const c = (icon: IconName, label: string, onPress: () => void): Cell => ({ icon, label, onPress });
  return (
    <Screen tabs title="Pay and send" actions={[{ icon: 'rotate-ccw-clock', label: 'Activity', onPress: () => go.to('Activity') }]}>
      <Search value={q} onChange={setQ} placeholder="Name, phone, alias or account" />
      {found ? (
        <Group>
          {found.map((p) => <Row key={p.id} letters={initials(p.name)} title={p.name} sub={`${p.number}, ${p.office}`} onPress={() => go.to('Send', { person: p.id })} />)}
          <Row icon="at-sign" title={`Send to the alias ${q.trim()}`} sub="We look up the name first" onPress={() => go.to('Bank', { mode: 'alias' })} />
        </Group>
      ) : <People />}
      <H>Send</H>
      <IconGrid cells={[c('user', 'To a person', () => go.to('Send')), c('repeat', 'My accounts', () => go.to('Send', { tab: 'own' })), c('landmark', 'Other bank', () => go.to('Bank', { mode: 'number' })), c('at-sign', 'To an alias', () => go.to('Bank', { mode: 'alias' }))]} />
      <H>Pay</H>
      <IconGrid cells={[c('hand-coins', 'Loan', () => go.to('Repay')), c('receipt', 'Bills', () => go.to('Bills')), c('smartphone', 'Airtime', () => go.to('Bill', { kind: 'airtime' })), c('badge-percent', 'Charges', () => go.to('Charges')), c('scan-line', 'Scan code', () => go.to('Scan')), c('layout-grid', 'Mini apps', () => go.main('MiniApps')), c('banknote', 'Exchange', () => go.to('Exchange')), c('graduation-cap', 'School', () => go.to('Bill', { kind: 'school' }))]} />
      <H>Get paid</H>
      <Group><Row icon="qr-code" title="My QR code" sub="Let a person scan it" onPress={() => go.to('Qr')} /><Row icon="at-sign" title="My alias" sub={CLIENT.alias} onPress={() => go.to('Alias')} /></Group>
    </Screen>
  );
}

export function More() {
  const go = useGo();
  const name = useStore((s) => s.name);
  const cart = useStore(cartSum);
  const [q, setQ] = useState('');
  type Item = [IconName, string, keyof Routes];
  const groups: [string, Item[]][] = [
    ['Save and borrow', [['hand-coins', 'Ask for loan', 'LoanNew'], ['piggy-bank', 'New savings', 'SavingsNew'], ['lock-keyhole', 'Fixed deposit', 'DepositNew'], ['pie-chart', 'Shares', 'SharesNew'], ['calculator', 'Calculator', 'Calculator'], ['clipboard-check', 'My requests', 'Applications'], ['shield-check', 'Guarantors', 'Guarantors'], ['folder', 'Pocket', 'Pocket']]],
    ['My money', [['wallet-cards', 'My cards', 'Cards'], ['gauge', 'Budget', 'Budget'], ['rotate-ccw-clock', 'Activity', 'Activity'], ['file-text', 'Statement', 'Statement'], ['receipt', 'Salary', 'Salary'], ['banknote', 'Exchange', 'Exchange'], ['badge-percent', 'Charges', 'Charges'], ['at-sign', 'My alias', 'Alias']]],
    ['Help', [['circle-question-mark', 'Help', 'Help'], ['map-pin', 'Branches', 'Branches'], ['settings', 'Settings', 'Settings'], ['info', 'About', 'About']]],
  ];
  const extra: Item[] = [['send', 'Send money', 'Send'], ['receipt', 'Bills', 'Bills'], ['scan-line', 'Scan a code', 'Scan'], ['shopping-bag', 'Shop', 'Shop'], ['smartphone', 'My phones', 'Phones'], ['lock-keyhole', 'Change my PIN', 'PinChange'], ['languages', 'Language', 'Language'], ['users', 'Beneficiaries', 'People'], ['bell', 'Notifications', 'Notifications'], ['file-lock-2', 'My data', 'MyData']];
  const open = (r: keyof Routes) => (go.to as (r: keyof Routes, p?: object) => void)(r, r === 'Language' ? { from: 'settings' } : undefined);
  const word = q.trim().toLowerCase();
  const hits = word ? [...groups.flatMap((g) => g[1]), ...extra].filter(([, l]) => l.toLowerCase().includes(word)) : null;
  return (
    <Screen tabs title="More" hero={
      <Tap onPress={() => go.to('Profile')} label="My profile" to={0.985} style={{ flexDirection: 'row', alignItems: 'center', gap: 14, paddingVertical: 10 }}><Ring size={58} dark>{initials(name)}</Ring><View style={{ flex: 1 }}><Txt w="display" size={21} c={color.white}>{name}</Txt><Txt size={13.5} c={color.onDark}>Profile, phone and security</Txt></View><Icon name="chevron-right" size={22} tone="onDark" /></Tap>
    }>
      <Search value={q} onChange={setQ} placeholder="Search the app" />
      {hits ? (hits.length ? <Group>{hits.map(([i, l, r]) => <Row key={l} icon={i} title={l} onPress={() => open(r)} />)}</Group> : <P center>Nothing found. Try another word.</P>) : null}
      {hits ? null : groups.map(([t, items]) => <View key={t} style={{ gap: 14 }}><H>{t}</H><IconGrid cells={items.map(([icon, label, r]) => ({ icon, label, onPress: () => open(r) }))} /></View>)}
      {!hits && cart ? <Group><Row icon="shopping-cart" title="Your cart in the Shop" sub={`${cart} items`} onPress={() => go.to('Cart')} /></Group> : null}
      {hits ? null : <View style={{ alignItems: 'center' }}><Chip>Preview with sample data</Chip></View>}
    </Screen>
  );
}
