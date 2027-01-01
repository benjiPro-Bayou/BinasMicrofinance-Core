import React, { useState } from 'react';
import { View } from 'react-native';
import { t } from '@binas/languages';
import { Big, Button, Buttons, Card, CardThumb, DOTS, Eye, Facts, Figure, Group, H, Icon, IconGrid, NightBox, Note, P, Pairs, Panel, Row, Screen, Select, Switch, Tabs, Tap, Txt, color, tick, type Cell } from '@binas/ui-mobile';
import type { Account, AccountPage as Page, Fee } from '../../data/server';
import { useMine } from '../../data/mine';
import { set, useSeen, useStore } from '../../data/store';
import { useGo, useParams } from '../../navigation/go';
import { loaded } from '../loaded';
import { addAmounts, amountText, dayText, isZero } from '../say';
import { kindName, lineTitle, lookOf, sumOf } from '../words';
import { AccountRow, moneyOf, useAccounts, useOrder } from './cards';
import { LineRows, useLatest } from './lines';

export function Accounts() {
  const go = useGo();
  const accounts = useAccounts();
  const all = useOrder(accounts.data?.items);
  const groups: [string, Account[]][] = [[t('Savings'), all.filter((a) => a.kind === 'savings')], [t('Deposits'), all.filter((a) => a.kind === 'fixed_deposit' || a.kind === 'recurring_deposit')], [t('Loans'), all.filter((a) => a.kind === 'loan')], [t('Shares'), all.filter((a) => a.kind === 'share')]];
  return (
    <Screen tabs title={t('Accounts')}>
      {loaded(accounts, () => (all.length ? null : <P>{t('You have no account that can be used in the app. Please ask your branch.')}</P>))}
      {groups.filter(([, list]) => list.length).map(([name, list]) => <View key={name} style={{ gap: 14 }}><H>{name}</H><Group>{list.map((a) => <AccountRow key={a.id} of={a} all={all} />)}</Group></View>)}
      <Group>
        <Row icon="receipt" title={t('Activity')} sub={t('The newest payments of all accounts')} onPress={() => go.to('Activity')} />
        <Row icon="file-text" title={t('Mini statement')} sub={t('One account, from a day to a day')} onPress={() => go.to('Statement')} />
        <Row icon="folder" title={t('Pocket')} sub={t('The total of the accounts that you pick')} onPress={() => go.to('Pocket')} />
      </Group>
      <Button kind="plain" icon="plus" label={t('Ask for an account or a loan')} onPress={() => go.main('Apply')} />
    </Screen>
  );
}

/** Charges that are not paid yet. */
export const Charges = ({ list, currency }: { list: Fee[]; currency: string }) => (list.length
  ? <><H>{t('Charges')}</H><Facts rows={list.map((f): [string, string] => [f.due_on ? `${f.name}, ${dayText(f.due_on)}` : f.name, `${currency} ${amountText(f.amount)}`])} /></>
  : null);

/** A savings account, a deposit or shares. */
export function AccountPage() {
  const go = useGo();
  const { id } = useParams('Account');
  const page = useMine<Page>(`/accounts/${id}`);
  const accounts = useAccounts();
  const { seen, flip } = useSeen();
  const a = page.data?.account ?? accounts.data?.items.find((x) => x.id === id);
  const on = seen(id);
  const show = (amount: string) => (on ? amountText(amount) : DOTS);
  if (!a) return <Screen title={t('Account')} onBack={go.back}>{loaded(page, () => null)}</Screen>;
  const shares = a.kind === 'share';
  const p = page.data;
  const facts: [string, string][] = shares
    ? [[t('Number of shares'), a.shares === undefined ? '' : on ? String(a.shares) : DOTS], [t('Price of one'), p?.price ? amountText(p.price) : '']]
    : a.kind === 'savings' ? [[t('Can use'), show(a.free)], [t('Interest'), p?.rate ? t('{rate}% a year', { rate: p.rate }) : t('None')]] : [[t('Interest'), p?.rate ? t('{rate}% a year', { rate: p.rate }) : t('None')], [t('Ends'), a.ends_on ? dayText(a.ends_on) : t('No end')]];
  const linesKey = `lines-${id}`;
  const cells: Cell[] = shares ? [] : [{ icon: 'file-text', label: t('Statement'), onPress: () => go.to('Statement', { id }) }, { icon: 'circle-question-mark', label: t('Report a problem'), onPress: () => go.to('ComplaintNew', { said: `${a.product} ${a.number}: ` }) }];
  return (
    <Screen title={a.product} onBack={go.back} hero={<Figure label={shares ? t('What they are worth') : t('Balance')} eye={<Eye on={on} of={t('the balance')} tone="onDark" onPress={() => flip(id)} />} value={moneyOf(a, a.balance, on)} facts={facts} />}>
      {a.state === 'dormant' ? <Note kind="warn">{t('This account was not used for a long time. Go to your branch to use it again.')}</Note> : null}
      {a.state === 'unclaimed' ? <Note kind="warn">{t('The money of this account was set aside because nobody used it. It is still yours. Go to your branch with your ID.')}</Note> : null}
      {a.state === 'pending' ? <Note>{t('This account is not open yet. Your branch tells you when it is.')}</Note> : null}
      {cells.length ? <IconGrid cells={cells} cols={2} /> : null}
      {loaded(page, (d) => (
        <>
          <Pairs rows={[
            [t('Number'), a.number], [t('Type'), kindName(a.kind)], [t('Opened'), dayText(a.opened_on)],
            ...(isZero(d.held) ? [] : [[t('On hold'), show(d.held)] as [string, string]]), ...(d.least && !isZero(d.least) ? [[t('Must stay on it'), amountText(d.least)] as [string, string]] : []),
            ...(d.interest && !isZero(d.interest) ? [[t('Interest not paid yet'), show(d.interest)] as [string, string]] : []),
          ]} />
          {d.parts.length ? <><H>{t('What to save')}</H><Group>{d.parts.map((x) => <Row key={x.number} letters={String(x.number)} title={dayText(x.due_on)} value={amountText(x.amount)} chip={isZero(addAmounts([x.amount, `-${x.paid}`])) ? ['good', t('Paid')] : x.late ? ['bad', t('Late')] : ['info', t('To pay')]} />)}</Group></> : null}
          <Charges list={d.fees} currency={a.currency} />
          <H eye={d.lines.length ? <Eye on={seen(linesKey)} of={t('the amounts of the payments')} onPress={() => flip(linesKey)} /> : undefined}>{t('Latest')}</H>
          {d.lines.length ? <LineRows rows={d.lines.map((line) => ({ line, of: a }))} seen={seen(linesKey)} /> : <P>{t('Nothing here yet.')}</P>}
          {d.lines.length && !shares ? <Button kind="plain" icon="file-text" label={t('See older payments')} onPress={() => go.to('Statement', { id })} /> : null}
        </>
      ))}
    </Screen>
  );
}

/** One payment. Who opens it wants to read it, so its amount shows. */
export function LinePage() {
  const go = useGo();
  const { line: l, of } = useParams('Line');
  const amount = `${of.currency} ${amountText(l.whole ?? l.amount)}`;
  return (
    <Screen title={t('Payment')} onBack={go.back}>
      <Card><Big value={amount}><Txt size={14.5} c={color.sub} center>{lineTitle(l)}</Txt></Big></Card>
      <Facts rows={[
        [t('Day'), dayText(l.date)], [t('Account'), `${of.product} ${of.number}`], ...(l.text ? [[t('About'), l.text] as [string, string]] : []),
        ...(l.whole ? [[t('Of it from the loan itself'), amountText(l.amount)] as [string, string]] : []), [t('Reference'), l.id.slice(-12).toUpperCase()],
      ]} />
      {l.undone ? <Note>{t('This was taken back later.')}</Note> : null}
      <Button kind="plain" label={t('Report a problem')} onPress={() => go.to('ComplaintNew', { said: `${lineTitle(l)}, ${amount}, ${dayText(l.date)}, ${of.number}, ${l.id.slice(-12).toUpperCase()}: ` })} />
    </Screen>
  );
}

export function Activity() {
  const go = useGo();
  const accounts = useAccounts();
  const all = useOrder(accounts.data?.items);
  const rows = useLatest(all, 200);
  const { seen, flip } = useSeen();
  const [tab, setTab] = useState<'all' | 'in' | 'out'>('all');
  const open = seen('activity');
  const some = rows.filter(({ line }) => tab === 'all' || (tab === 'out') === line.amount.startsWith('-'));
  return (
    <Screen title={t('Activity')} onBack={go.back} actions={[{ icon: open ? 'eye' : 'eye-off', label: open ? t('Hide {what}', { what: t('the amounts') }) : t('Show {what}', { what: t('the amounts') }), onPress: () => { tick(); flip('activity'); } }]}>
      <Group><Row icon="file-text" title={t('Mini statement')} sub={t('One account, from a day to a day')} onPress={() => go.to('Statement')} /></Group>
      <Tabs value={tab} onChange={setTab} items={[['all', t('All')], ['in', t('Money in')], ['out', t('Money out')]]} />
      <Panel id={tab}>{some.length ? <LineRows rows={some} seen={open} names /> : <P center>{t('Nothing here yet.')}</P>}</Panel>
      <P>{t('This page shows the newest payments. The mini statement shows all of them.')}</P>
    </Screen>
  );
}

/** The order of the cards on Home, and which ones show there. It is kept on this phone. */
export function HomeCards() {
  const go = useGo();
  const accounts = useAccounts();
  const all = useOrder(accounts.data?.items);
  const hidden = useStore((s) => s.hidden);
  const move = (n: number, by: number) => { tick(); const order = all.map((a) => a.id); [order[n], order[n + by]] = [order[n + by]!, order[n]!]; set({ order }); };
  const Arrow = ({ n, by, name }: { n: number; by: number; name: string }) => {
    const off = n + by < 0 || n + by >= all.length;
    return <Tap onPress={() => move(n, by)} disabled={off} label={by < 0 ? t('Move {name} up', { name }) : t('Move {name} down', { name })} style={{ width: 40, height: 46, alignItems: 'center', justifyContent: 'center' }}><Icon name={by < 0 ? 'arrow-up' : 'arrow-down'} size={21} /></Tap>;
  };
  return (
    <Screen title={t('Cards on Home')} onBack={go.back}>
      <P>{t('Choose the order of your cards and which ones show on Home. A card that does not show still works.')}</P>
      {loaded(accounts, () => (
        <Group>{all.map((a, n) => {
          const name = `${a.product} ${a.number}`;
          return (
            <View key={a.id} style={{ flexDirection: 'row', alignItems: 'center', gap: 8, minHeight: 72 }}>
              <CardThumb look={lookOf(a, all)} size={46} /><View style={{ flex: 1 }}><Txt w="semi" size={14.5}>{a.product}</Txt><Txt size={12.5} nums c={color.sub}>{a.number}</Txt></View>
              <Arrow n={n} by={-1} name={name} /><Arrow n={n} by={1} name={name} />
              <Switch label={t('Show {name} on Home', { name })} value={!hidden.includes(a.id)} onChange={(on) => set({ hidden: on ? hidden.filter((x) => x !== a.id) : [...hidden, a.id] })} />
            </View>
          );
        })}</Group>
      ))}
    </Screen>
  );
}

/** The accounts that the client picked, with their total. */
export function Pocket() {
  const go = useGo();
  const accounts = useAccounts();
  const all = useOrder(accounts.data?.items);
  const pocket = useStore((s) => s.pocket);
  const { seen, flip } = useSeen();
  const [pick, setPick] = useState('');
  const [taking, setTaking] = useState(false);
  const can = all.filter((a) => a.kind !== 'loan');
  const mine = can.filter((a) => pocket.includes(a.id));
  const rest = can.filter((a) => !pocket.includes(a.id));
  const now = rest.find((a) => a.id === pick) ?? rest[0];
  const currencies = [...new Set(mine.map((a) => a.currency))];
  return (
    <Screen title={t('Pocket')} onBack={go.back}>
      <P>{t('Keep the accounts that you use most in one place.')}</P>
      {loaded(accounts, () => (
        <>
          {mine.length ? <NightBox><Figure label={t('Total in the pocket')} eye={<Eye on={seen('pocket')} of={t('the total in the pocket')} tone="onDark" onPress={() => flip('pocket')} />} value={seen('pocket') ? currencies.map((c) => `${c} ${amountText(sumOf(mine, c, 'balance'))}`).join(' + ') : DOTS} facts={[[t('Accounts'), String(mine.length)]]} /></NightBox> : null}
          <Group>{mine.map((a) => (taking ? <Row key={a.id} lead={<CardThumb look={lookOf(a, all)} />} title={a.product} sub={a.number} right={<Icon name="delete" tone="red" size={28} />} onPress={() => set({ pocket: pocket.filter((x) => x !== a.id) })} /> : <AccountRow key={a.id} of={a} all={all} />))}</Group>
          {now && !taking ? <Card><Select label={t('Add an account')} value={now.id} options={rest.map((a) => ({ id: a.id, label: a.product, sub: a.number }))} onChange={setPick} /></Card> : null}
          <Buttons>
            {now && !taking ? <Button label={t('Put it into the pocket')} onPress={() => set({ pocket: [...pocket, now.id] })} /> : null}
            {mine.length ? <Button kind={taking ? 'main' : 'plain'} label={taking ? t('Done') : t('Take an account out')} onPress={() => setTaking(!taking)} /> : null}
          </Buttons>
        </>
      ))}
    </Screen>
  );
}
