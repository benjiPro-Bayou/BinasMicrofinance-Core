import React from 'react';
import { View } from 'react-native';
import { t } from '@binas/languages';
import { BarButton, Button, Card, DOTS, Eye, Group, H, IconGrid, Note, P, Ring, Row, Screen, Tap, Txt, color } from '@binas/ui-mobile';
import type { Inbox } from '../../data/server';
import { useMine } from '../../data/mine';
import * as session from '../../data/session';
import { useSeen, useStore } from '../../data/store';
import { useGo } from '../../navigation/go';
import { Carousel, moneyOf, useAccounts, useCards, useOrder } from '../accounts/cards';
import { LineRows, useLatest } from '../accounts/lines';
import { loaded } from '../loaded';
import { amountText, dayText } from '../say';
import { useMiniApps } from '../miniapps/pages';
import { usePhoneLoans, useWallets } from '../wallet/pages';
import { lowerText } from '../signin/pages';
import { sumOf } from '../words';

const letters = (name: string) => name.split(' ').map((x) => x[0]).slice(0, 2).join('').toUpperCase();
function greeting() {
  const hour = new Date().getHours();
  return hour < 12 ? t('Good morning') : hour < 17 ? t('Good afternoon') : t('Good evening');
}

export function Home() {
  const go = useGo();
  const me = useStore((s) => s.me);
  const accounts = useAccounts();
  const inbox = useMine<Inbox>('/inbox');
  const all = useOrder(accounts.data?.items);
  const cards = useCards().cards.data;
  const apps = useMiniApps();
  const quick = usePhoneLoans();
  const { seen, flip } = useSeen();
  const latest = useLatest(all, 5);
  if (!me) return null;
  const shown = all.filter((a) => !a.card?.hidden);
  const currency = me.currency ?? all[0]?.currency ?? '';
  const loan = all.filter((a) => a.kind === 'loan' && a.next_on).sort((a, b) => (a.next_on! < b.next_on! ? -1 : 1))[0];
  return (
    <Screen tabs deco="rosette" hero={
      <View style={{ gap: 18 }}>
        <View style={{ flexDirection: 'row', alignItems: 'center', gap: 12 }}>
          <Tap onPress={() => go.to('MyData')} label={t('My data')} to={0.92}><Ring size={46} dark>{letters(me.name)}</Ring></Tap>
          <View style={{ flex: 1 }}><Txt size={13.5} c={color.onDark}>{greeting()}</Txt><Txt size={17.5} w="medium" c={color.white} numberOfLines={1}>{me.name}</Txt></View>
          <View style={{ marginRight: -8 }}><BarButton icon="bell" label={t('Messages')} badge={inbox.data?.unread} onPress={() => go.to('Inbox')} /></View>
        </View>
        {all.length ? (
          <View style={{ flexDirection: 'row', alignItems: 'flex-end' }}>
            <View style={{ flex: 1, gap: 2 }}><Txt size={14} c={color.onDark}>{t('You can use, {currency}', { currency })}</Txt><Txt w="display" size={41} c={color.white} adjustsFontSizeToFit numberOfLines={1}>{seen('total') ? amountText(sumOf(all.filter((a) => a.kind === 'savings'), currency, 'free')) : DOTS}</Txt></View>
            <Eye on={seen('total')} of={t('the total')} tone="onDark" size={29} box={48} onPress={() => flip('total')} />
          </View>
        ) : null}
        {shown.length ? <Carousel list={shown} all={all} pays={cards?.default_id} /> : null}
      </View>
    }>
      {me.lower_until && me.lower_most ? <Note>{lowerText(`${me.lower_currency ?? ''} ${amountText(me.lower_most)}`.trim(), me.lower_until)}</Note> : null}
      {loaded(accounts, () => (all.length ? null : <P>{t('You have no account that can be used in the app. Please ask your branch.')}</P>))}
      {cards?.lost ? <Note kind="warn" action={t('My cards')} onAction={() => go.to('Cards')}>{t('The card that paid by itself cannot be used any more. Choose another one.')}</Note> : null}
      <IconGrid cells={[
        { icon: 'send', label: t('Send money'), onPress: () => go.to('Send') }, { icon: 'landmark', label: t('Another bank'), onPress: () => go.to('Bank') },
        { icon: 'receipt', label: t('Bills and airtime'), onPress: () => go.to('Bills') }, { icon: 'scan-line', label: t('Scan to pay'), onPress: () => go.to('Scan') },
        { icon: 'qr-code', label: t('Receive money'), onPress: () => go.to('MyQr') }, { icon: 'pie-chart', label: t('Budget'), onPress: () => go.to('Budget') },
        ...(apps.data?.items.length ? [{ icon: 'layout-grid' as const, label: t('Mini apps'), onPress: () => go.to('MiniApps') }] : []),
        { icon: 'hand-coins', label: t('Ask for a loan'), onPress: () => (quick.data?.items.length ? go.to('PhoneLoans') : go.main('Apply')) }, { icon: 'circle-question-mark', label: t('Help'), onPress: () => go.to('Help') },
      ]} />
      {loan ? (
        <Card style={{ gap: 12 }}>
          <View style={{ flexDirection: 'row', alignItems: 'center', gap: 12 }}>
            <View style={{ flex: 1 }}><Txt size={14} c={loan.late ? color.bad : color.sub}>{loan.late ? t('A loan payment is late') : t('Loan payment, {when}', { when: dayText(loan.next_on!) })}</Txt><Txt w="display" size={26}>{moneyOf(loan, loan.late ?? loan.next_amount ?? '0')}</Txt></View>
            <View style={{ width: 118 }}><Button kind="plain" label={t('See it')} onPress={() => go.to('Loan', { id: loan.id })} /></View>
          </View>
        </Card>
      ) : null}
      {latest.length ? <H more={t('See all')} onMore={() => go.to('Activity')} eye={<Eye on={seen('latest')} of={t('the latest amounts')} onPress={() => flip('latest')} />}>{t('Latest')}</H> : null}
      <LineRows rows={latest} seen={seen('latest')} names />
    </Screen>
  );
}

export function More() {
  const go = useGo();
  const start = useStore((s) => s.start);
  const inbox = useMine<Inbox>('/inbox');
  const unread = inbox.data?.unread ?? 0;
  const apps = useMiniApps();
  const quick = usePhoneLoans();
  const wallets = useWallets();
  return (
    <Screen tabs title={t('More')}>
      <Group>
        <Row icon="bell" title={t('Messages')} chip={unread ? ['info', unread >= 100 ? '99+' : String(unread)] : undefined} onPress={() => go.to('Inbox')} />
        <Row icon="clipboard-check" title={t('My requests')} sub={t('Loans, accounts and corrections')} onPress={() => go.to('Requests')} />
        <Row icon="shield-check" title={t('Guarantees')} sub={t('People who ask me to stand for their loan')} onPress={() => go.to('Guarantees')} />
      </Group>
      <H>{t('My money')}</H>
      <Group>
        <Row icon="file-text" title={t('Mini statement')} sub={t('One account, from a day to a day')} onPress={() => go.to('Statement')} />
        <Row icon="wallet-cards" title={t('My cards')} sub={t('Names, colors, and the card that pays')} onPress={() => go.to('Cards')} />
        <Row icon="rotate-ccw-clock" title={t('My payments')} sub={t('Receipts and codes of before')} onPress={() => go.to('Payments')} />
        <Row icon="pie-chart" title={t('Budget')} sub={t('What you want to spend in a month')} onPress={() => go.to('Budget')} />
        {apps.data?.items.length ? <Row icon="layout-grid" title={t('Mini apps')} sub={apps.data.items.map((a) => a.name).join(', ')} onPress={() => go.to('MiniApps')} /> : null}
        {wallets.data?.items.length ? <Row icon="wallet" title={t('Mobile wallet')} sub={t('An account that belongs to your phone number')} onPress={() => go.to('Wallets')} /> : null}
        {quick.data?.items.length ? <Row icon="hand-coins" title={t('Loans on the phone')} sub={t('Small loans that come at once')} onPress={() => go.to('PhoneLoans')} /> : null}
        <Row icon="at-sign" title={t('My short names')} sub={t('So that others find you without your account number')} onPress={() => go.to('Aliases')} />
        <Row icon="folder" title={t('Pocket')} sub={t('The total of the accounts that you pick')} onPress={() => go.to('Pocket')} />
      </Group>
      <H>{t('Help')}</H>
      <Group>
        <Row icon="circle-question-mark" title={t('Help')} sub={t('Call us, or tell us what is wrong')} onPress={() => go.to('Help')} />
        <Row icon="map-pin" title={t('Branches')} onPress={() => go.to('Branches')} />
      </Group>
      <H>{t('Me')}</H>
      <Group>
        <Row icon="user" title={t('My data')} sub={t('What we know, and what you allow')} onPress={() => go.to('MyData')} />
        <Row icon="settings" title={t('Settings')} sub={t('Language, mode, PIN and phones')} onPress={() => go.to('Settings')} />
        <Row icon="log-out" title={t('Sign out')} onPress={() => session.signOut()} />
      </Group>
      {start?.name ? <P center>{start.name}</P> : null}
    </Screen>
  );
}
