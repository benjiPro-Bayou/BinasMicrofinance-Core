import React, { useEffect, useState } from 'react';
import { View, useWindowDimensions } from 'react-native';
import Animated, { Extrapolation, interpolate, useAnimatedScrollHandler, useAnimatedStyle, useSharedValue, type SharedValue } from 'react-native-reanimated';
import { t } from '@binas/languages';
import { AccountCard, CardThumb, DOTS, Eye, LOOKS, Row, Tap, color } from '@binas/ui-mobile';
import type { Account, Accounts, Card, Cards, Input } from '../../data/server';
import { useMine } from '../../data/mine';
import { mine } from '../../data/session';
import { useSeen } from '../../data/store';
import { useGo, type Go } from '../../navigation/go';
import { amountText, dayText } from '../say';
import { kindName, lookOf, until } from '../words';

export const useAccounts = () => useMine<Accounts>('/accounts');
/** An own account as the client arranged it. The name of the client takes the place of the name of the product. */
export type Own = Account & { card?: Card };
/** The accounts in the order of the client, each with its card. A loan has no card and comes last. */
export function useOrder(list: Account[] = []): Own[] {
  const cards = useMine<Cards>('/cards').data?.items ?? [];
  const at = (a: Account) => { const n = cards.findIndex((c) => c.account.id === a.id); return n < 0 ? cards.length : n; };
  return list.map((a): Own => { const card = cards.find((c) => c.account.id === a.id); return { ...a, product: card?.name ?? a.product, card }; }).sort((a, b) => at(a) - at(b));
}
export const ownOf = (c: Card): Own => ({ ...c.account, product: c.name ?? c.account.product, card: c });
export function useCards() {
  const cards = useMine<Cards>('/cards');
  return { cards, own: (cards.data?.items ?? []).map(ownOf), error: cards.error };
}
/** Keeps the whole arrangement: order, names, colors, and the card that pays by itself. Without one the app asks each time. */
export const saveCards = (items: Card[], default_id?: string) => mine('PUT', '/cards', { default_id, items: items.map((c) => ({ account_id: c.account.id, name: c.name, color: c.color, hidden: c.hidden, pays: c.pays })) } satisfies Input['cards']);
export const openAccount = (go: Go, a: Account) => (a.kind === 'loan' ? go.to('Loan', { id: a.id }) : go.to('Account', { id: a.id }));
/** An amount with its currency, or six dots. */
export const moneyOf = (a: Account, amount: string, seen = true) => (seen ? `${a.currency} ${amountText(amount)}` : DOTS);

function cardNote(a: Account, seen: boolean) {
  if (a.state === 'pending') return t('Not open yet');
  if (a.state === 'dormant') return t('Not used for long');
  if (a.state === 'unclaimed') return t('Unclaimed');
  if (a.kind === 'loan') return a.late ? t('A payment is late') : a.next_on ? t('Next {when}', { when: dayText(a.next_on) }) : '';
  if (a.kind === 'share') return a.shares === undefined ? '' : t('{n} shares', { n: seen ? a.shares : DOTS });
  if (a.kind === 'savings') return t('Can use {amount}', { amount: seen ? amountText(a.free) : DOTS });
  return a.ends_on ? until(a.ends_on) : '';
}
/** A card with its own eye button. */
export function AccountTile({ of: a, all, width, pays, onPress }: { of: Own; all: Own[]; width?: number | `${number}%`; /** It pays by itself. */ pays?: boolean; onPress?: () => void }) {
  const { seen, flip } = useSeen();
  const on = seen(a.id);
  const look = lookOf(a, all);
  const card = <AccountCard look={look} name={a.product} isDefault={pays} width={width} number={a.number} note={cardNote(a, on)} value={moneyOf(a, a.balance, on)} />;
  // The eye lies over the card and not in it, so that a screen reader finds both buttons and a tap on it does not open the card.
  return (
    <View>
      {onPress ? <Tap onPress={onPress} label={`${a.product} ${a.number}, ${on ? moneyOf(a, a.balance) : t('Hidden')}`} to={0.96}>{card}</Tap> : card}
      <View style={{ position: 'absolute', right: 9, bottom: 36 }}><Eye on={on} of={t('the amount of {name}', { name: `${a.product} ${a.number}` })} tone={LOOKS[look].text === '#FFFFFF' ? 'onDark' : undefined} onPress={() => flip(a.id)} /></View>
    </View>
  );
}
export function AccountRow({ of: a, all, onPress }: { of: Own; all: Own[]; onPress?: () => void }) {
  const go = useGo();
  const { seen, flip } = useSeen();
  return <Row lead={<CardThumb look={lookOf(a, all)} />} title={a.product} sub={`${kindName(a.kind)}, ${a.number}`} amount={moneyOf(a, a.balance, seen(a.id))} chip={a.late ? ['bad', t('Late')] : undefined}
    button={<Eye on={seen(a.id)} of={t('the amount of {name}', { name: `${a.product} ${a.number}` })} onPress={() => flip(a.id)} />} onPress={onPress ?? (() => openAccount(go, a))} />;
}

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
export function Carousel({ list, all, pays }: { list: Own[]; all: Own[]; pays?: string }) {
  const go = useGo();
  const { width } = useWindowDimensions();
  const x = useSharedValue(0);
  // Two cards fit on the screen. The others come a moment later, so that Home opens at once.
  const [every, setEvery] = useState(false);
  useEffect(() => { const late = setTimeout(() => setEvery(true), 600); return () => clearTimeout(late); }, []);
  const onScroll = useAnimatedScrollHandler((e) => { x.value = e.contentOffset.x; });
  return (
    <View style={{ gap: 12 }}>
      <Animated.ScrollView horizontal onScroll={onScroll} scrollEventThrottle={16} snapToInterval={STEP} decelerationRate="fast" showsHorizontalScrollIndicator={false} style={{ marginHorizontal: -20 }} contentContainerStyle={{ paddingLeft: 20, paddingRight: Math.max(20, width - 292), gap: 12 }} accessibilityLabel={t('My accounts')}>
        {list.slice(0, every ? list.length : 2).map((a, i) => <Slide key={a.id} i={i} x={x}><AccountTile of={a} all={all} pays={a.id === pays} onPress={() => openAccount(go, a)} /></Slide>)}
      </Animated.ScrollView>
      {list.length > 1 ? <View style={{ flexDirection: 'row', justifyContent: 'center', gap: 6 }}>{list.map((a, i) => <Dot key={a.id} i={i} x={x} />)}</View> : null}
    </View>
  );
}
