import React from 'react';
import { inCurrency, money, shortDay } from '@binas/format';
import { AccountCard, CardThumb, DOTS, Eye, LOOKS, MoneyTxt, Row, Tap } from '@binas/ui-mobile';
import type { AccountId } from '../../data/sample';
import { accountOf, nameOf, nextPayment, usable, useSeen, useStore, type State } from '../../data/store';
import { useGo, type Go } from '../../navigation/go';

/** Small text on the card: what can be used, or why it cannot pay. */
export function cardNote(s: State, id: AccountId, seen: boolean) {
  const a = accountOf(id);
  if (id === 'loan') { const n = nextPayment(s); return n ? `Next ${shortDay(n.day)}` : 'Paid back'; }
  if (id === 'sha') return '100.00 each';
  if (a.use === 'pay') return s.blocked.includes(id) ? 'Payments are off' : `Can use ${seen ? money(usable(s, id)) : DOTS}`;
  return a.why.replace('Locked until', 'Until');
}
export function openAccount(go: Go, id: AccountId) {
  if (id === 'loan') go.to('Loan');
  else if (id === 'dep' || id === 'sch') go.to('Deposit', { id });
  else if (id === 'sha') go.to('Shares');
  else go.to('Card', { id });
}
/** A card with its own eye button. */
export function AccountTile({ id, width, onPress }: { id: AccountId; width?: number | `${number}%`; onPress?: () => void }) {
  const s = useStore((x) => x);
  const { seen, flip } = useSeen();
  const on = seen(id);
  const a = accountOf(id);
  const card = (
    <AccountCard look={s.look[id]} name={nameOf(s, id)} isDefault={!s.ask && s.main === id} width={width} number={a.tail} note={cardNote(s, id, on)}
      value={<MoneyTxt w="display" size={28} c={LOOKS[s.look[id]].text} value={s.balances[id]} prefix={a.currency === 'USD' ? 'USD ' : ''} hidden={!on} />}
      eye={<Eye on={on} of={`the amount of ${nameOf(s, id)}`} tone={LOOKS[s.look[id]].text === '#FFFFFF' ? 'onDark' : undefined} onPress={() => flip(id)} />} />
  );
  return onPress ? <Tap onPress={onPress} label={`${nameOf(s, id)}, ${on ? inCurrency(s.balances[id], a.currency) : 'amount hidden'}`} to={0.96}>{card}</Tap> : card;
}
export function CardRow({ id }: { id: AccountId }) {
  const s = useStore((x) => x);
  const go = useGo();
  const { seen, flip } = useSeen();
  const a = accountOf(id);
  const why = id === 'loan' ? ', you owe' : id === 'sha' || a.use === 'pay' ? '' : `, ${a.why[0]!.toLowerCase()}${a.why.slice(1)}`;
  return <Row lead={<CardThumb look={s.look[id]} />} title={nameOf(s, id)} tag={!s.ask && s.main === id} sub={a.tail + why} amount={seen(id) ? inCurrency(s.balances[id], a.currency) : DOTS} right={<Eye on={seen(id)} of={`the amount of ${nameOf(s, id)}`} onPress={() => flip(id)} />} onPress={() => go.to('Card', { id })} />;
}
