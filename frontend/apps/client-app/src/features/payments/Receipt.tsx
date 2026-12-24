import React from 'react';
import { View } from 'react-native';
import { fullDay, inCurrency, money } from '@binas/format';
import { Button, Buttons, Card, Chip, Facts, P, Screen, Seal, Txt, Big, color } from '@binas/ui-mobile';
import { accountOf, getState, nameOf, nextPayment, useSeen, useStore, type Receipt as R } from '../../data/store';
import { useGo, useParams } from '../../navigation/go';
import { CategoryRow } from './PaySheets';
import { share } from '../share';

export const LineTop = ({ amount, text, hold, rows }: { amount: string; text: string; hold?: boolean; rows: [string, string][] }) => (
  <Card><View style={{ alignItems: 'center' }}><Seal kind={hold ? 'wait' : 'good'} /></View><Big value={amount}><View style={{ flexDirection: 'row', gap: 8, flexWrap: 'wrap', justifyContent: 'center' }}><Chip tone={hold ? 'wait' : 'good'}>{hold ? 'On hold' : 'Completed'}</Chip><Txt size={14.5} c={color.sub}>{text}</Txt></View></Big><Facts bare rows={rows} /></Card>
);

/** What the client reads after a payment: paid, still checking, not paid, or money back. */
export function Receipt() {
  const go = useGo();
  const { receipt: r } = useParams('Receipt');
  const s = useStore((x) => x);
  const total = r.amount + r.fee;
  const { seen } = useSeen();
  const big = r.big ?? inCurrency(total, r.from === 'usd' ? 'USD' : 'ETB');
  const from = `${nameOf(s, r.from)} ${accountOf(r.from).tail}`;
  const text = [r.done, big, `${r.title}`, `From: ${from}`, `Reference: ${r.reference}`, r.time, '(Sample from the Binas Core preview)'].join('\n');
  const home: [string, () => void] = {
    send: ['Back to home', () => go.main()], bank: ['Back to home', () => go.main()], move: ['Back to home', () => go.main()], exchange: ['Back to home', () => go.main()],
    bill: ['Back to bills', () => go.fresh('Bills')], repay: ['Back to my loan', () => go.fresh('Loan')], charge: ['Back to charges', () => go.fresh('Charges')],
    mini: ['Back to the service', () => go.fresh('MiniApp', { name: r.miniApp ?? 'Ride' })], shop: ['See my order', () => go.fresh('Orders')],
  }[r.kind] as [string, () => void];
  if (r.status !== 'paid') {
    const v = {
      pending: { seal: 'wait', chip: 'Pending', tone: 'wait', after: 'we are checking', body: 'Your money is on hold. Please do not pay again. We send you a message when the answer arrives.', title: 'Checking' },
      failed: { seal: 'bad', chip: 'Failed', tone: 'bad', after: 'no money was taken', body: 'The payment was not accepted. Your card and your budget are as before. You can try again.', title: 'Not paid' },
      refund: { seal: 'good', chip: 'Returned', tone: 'info', after: `from ${r.to}`, body: 'The money is back on the card you paid from, and back in your budget.', title: 'Money back' },
    }[r.status] as { seal: 'wait' | 'bad' | 'good'; chip: string; tone: 'wait' | 'bad' | 'info'; after: string; body: string; title: string };
    return (
      <Screen title={v.title} onBack={() => go.main()}>
        <Card><View style={{ alignItems: 'center' }}><Seal kind={v.seal} /></View><Big value={big}><View style={{ flexDirection: 'row', gap: 8 }}><Chip tone={v.tone}>{v.chip}</Chip><Txt size={14.5} c={color.sub}>{v.after}</Txt></View></Big><P center>{v.body}</P></Card>
        <Buttons>{r.status === 'failed' ? <Button label="Try again" onPress={() => { const { id, status, reference, time, from: f, ...intent } = r; void [id, status, reference, time]; go.swap('Confirm', { intent: { ...intent, from: r.kind === 'move' || r.kind === 'exchange' ? f : undefined }, choose: true }); }} /> : null}<Button kind={r.status === 'failed' ? 'plain' : 'main'} label="See activity" onPress={() => go.fresh('Activity')} /><Button kind="plain" label="Back to home" onPress={() => go.main()} /></Buttons>
      </Screen>
    );
  }
  const next = r.kind === 'repay' ? nextPayment(getState()) : undefined;
  const rows: [string, string][] = [['From', from], ...r.rows.filter(([k]) => k !== 'From' && k !== 'Date'), ...(r.kind === 'repay' ? [['Next payment', next ? fullDay(next.day) : 'None, the loan is paid back'] as [string, string]] : []), ['Reference', r.reference], ['Time', r.time]];
  return (
    <Screen title={r.done} onBack={() => go.main()}>
      <Card>
        <View style={{ alignItems: 'center' }}><Seal /></View>
        <Big value={big}><View style={{ flexDirection: 'row', gap: 8, flexWrap: 'wrap', justifyContent: 'center' }}><Chip tone="good">{['send', 'bank', 'move', 'exchange'].includes(r.kind) ? 'Success' : 'Paid'}</Chip><Txt size={14.5} c={color.sub}>{r.doneText}</Txt></View></Big>
        <Facts bare rows={rows} />
      </Card>
      {r.category ? <Card pad={0} style={{ paddingHorizontal: 16, paddingVertical: 2 }}><CategoryRow id={r.category} /></Card> : null}
      <Buttons>
        <Button label={home[0]} onPress={home[1]} />
        <Button kind="plain" icon="share-2" label="Share receipt" onPress={() => share(text)} />
        {r.kind === 'shop' ? <Button kind="plain" label="Back to the shop" onPress={() => go.fresh('Shop')} /> : null}
      </Buttons>
      <P center size={13}>{`Sample: no real money moved.${seen(r.from) ? ` ${nameOf(s, r.from)} now has ${money(s.balances[r.from])}.` : ''}`}</P>
    </Screen>
  );
}
