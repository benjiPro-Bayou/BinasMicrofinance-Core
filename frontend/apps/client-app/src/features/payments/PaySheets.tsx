import * as LocalAuthentication from 'expo-local-authentication';
import React, { useState } from 'react';
import { Platform, View, useWindowDimensions } from 'react-native';
import { money, type Minor } from '@binas/format';
import { Bar, Button, Card, CardThumb, Chip, DOTS, Group, Icon, Note, PinPad, Radio, Row, Sheet, Switch, Tap, Txt, Bead, color, isLight, tick } from '@binas/ui-mobile';
import { CATEGORIES, category, type AccountId, type CategoryId } from '../../data/sample';
import { accountOf, budget, canPay, getState, nameOf, payers, pin, set, usable, useSeen, useStore } from '../../data/store';
import { isEasyPin } from '../../data/rules';
import { useGo } from '../../navigation/go';

/** Checks a PIN. In the preview any six digits work, except easy ones. After the client chose a PIN, only that one works. */
export function checkPin(value: string, onLocked: () => void): string | void {
  const good = pin.isChosen() ? pin.matches(value) : !isEasyPin(value);
  if (good) return pin.right();
  const left = 5 - pin.wrong();
  if (left <= 0) {
    pin.right();
    onLocked();
    return 'Wrong PIN.';
  }
  return `Wrong PIN. ${left} ${left === 1 ? 'try' : 'tries'} left.`;
}
export const pinHint = () => (pin.isChosen() ? 'Preview: use the PIN that you chose.' : 'Preview: any 6 digits work. 123456 shows a wrong PIN.');

/** Asks for the finger or the face with the window of the phone. Without one set up, the preview just goes on. */
export async function askFinger(reason: string): Promise<boolean> {
  if (Platform.OS === 'web') return true;
  try {
    if (!(await LocalAuthentication.hasHardwareAsync()) || !(await LocalAuthentication.isEnrolledAsync())) return true;
    return (await LocalAuthentication.authenticateAsync({ promptMessage: reason, cancelLabel: 'Use my PIN', disableDeviceFallback: true })).success;
  } catch {
    return false;
  }
}

export function PinSheet({ open, onClose, onDone, why = 'Your PIN is the approval of this payment.' }: { open: boolean; onClose: () => void; onDone: () => void; why?: string }) {
  const go = useGo();
  const { height } = useWindowDimensions();
  const [busy, setBusy] = useState(false);
  const light = isLight();
  const fingerPay = useStore((s) => s.settings.fingerPay);
  const finish = () => { setBusy(true); setTimeout(() => { setBusy(false); onClose(); onDone(); }, 750); };
  return (
    <Sheet open={open} onClose={busy ? () => {} : onClose} dark={!light}>
      <View style={{ alignItems: 'center', gap: 6, paddingTop: 6 }}><Txt w="display" size={26} c={light ? color.ink : color.white}>{busy ? 'One moment' : 'Enter your PIN'}</Txt><Txt size={14.5} c={light ? color.sub : color.onDark} center>{busy ? 'We are sending it.' : why}</Txt></View>
      <View style={{ paddingTop: 14 }}>
        <PinPad busy={busy} size={height < 720 ? 60 : 68} onFinger={fingerPay ? async () => { if (await askFinger('Confirm with your fingerprint')) finish(); } : undefined}
          onFull={(p) => { const e = checkPin(p, () => { onClose(); go.to('PinLocked'); }); if (e) return e; finish(); }} />
      </View>
      <View style={{ flexDirection: 'row', justifyContent: 'center', gap: 34 }}>
        <Tap onPress={() => { onClose(); go.to('PinForgot'); }} style={{ minHeight: 44, justifyContent: 'center' }}><Txt w="semi" size={14.5} c={light ? color.deep : color.gold}>Forgot PIN?</Txt></Tap>
        <Tap onPress={onClose} style={{ minHeight: 44, justifyContent: 'center' }}><Txt w="semi" size={14.5} c={light ? color.deep : color.gold}>Cancel</Txt></Tap>
      </View>
      <Txt size={12.5} c={light ? color.sub : color.onDark} center>{pinHint()}</Txt>
    </Sheet>
  );
}

/** Which card pays, and which budget it counts in. */
export function usePayFrom(total: Minor, cat?: CategoryId, start?: AccountId) {
  const s = useStore((x) => x);
  const [chosen, setChosen] = useState<AccountId | null>(start ?? null);
  const [kind, setKind] = useState<CategoryId | undefined>(cat);
  const from = chosen ?? (s.ask ? null : s.main);
  const ok = !!from && canPay(s, from) && usable(s, from) >= total;
  return { from, setFrom: setChosen, category: kind, setCategory: setKind, ok, total };
}
export type PayFromState = ReturnType<typeof usePayFrom>;

export function PayFrom({ pay, title = true }: { pay: PayFromState; title?: boolean }) {
  const s = useStore((x) => x);
  const go = useGo();
  const [sheet, setSheet] = useState<'card' | 'cat' | null>(null);
  const { from, total } = pay;
  const { seen } = useSeen();
  return (
    <View style={{ gap: 12 }}>
      {title ? <Txt w="display" size={20}>Pay from</Txt> : null}
      <Card pad={0} style={{ paddingHorizontal: 16, paddingVertical: 2 }}>
        <Row lead={<CardThumb look={from ? s.look[from] : 'Pearl'} plus={!from} />} title={from ? nameOf(s, from) : 'Choose a card'} tag={!!from && !s.ask && from === s.main} sub={from ? `${accountOf(from).tail}, ${seen(from) ? money(usable(s, from)) : DOTS}` : 'You asked us to ask each time'} right={<Change />} onPress={() => setSheet('card')} />
        {pay.category ? <View style={{ borderTopWidth: 1, borderTopColor: color.line }}><CategoryRow id={pay.category} more={total} onPress={() => setSheet('cat')} /></View> : null}
      </Card>
      {from && !pay.ok ? <Note kind="bad">{canPay(s, from) ? `${seen(from) ? `${nameOf(s, from)} has ${money(usable(s, from))} to use` : `${nameOf(s, from)} has too little money`}. This needs ${money(total)}. Choose another card.` : `Payments are off for ${nameOf(s, from)}. Choose another card.`}</Note> : null}
      <CardSheet open={sheet === 'card'} onClose={() => setSheet(null)} total={total} from={from} onPick={pay.setFrom} onCards={() => { setSheet(null); go.to('Cards'); }} />
      <CategorySheet open={sheet === 'cat'} onClose={() => setSheet(null)} value={pay.category} onPick={pay.setCategory} onBudgets={() => { setSheet(null); go.to('Budget'); }} />
    </View>
  );
}
const Change = () => <View style={{ flexDirection: 'row', alignItems: 'center', gap: 3 }}><Txt size={14} w="semi" c={color.deep}>Change</Txt><Icon name="chevron-right" size={16} /></View>;

/** The category with its budget. `more` is the payment that is being made, shown in gold. */
export function CategoryRow({ id, more = 0, onPress, sub }: { id: CategoryId; more?: Minor; onPress?: () => void; sub?: string }) {
  const s = useStore((x) => x);
  const go = useGo();
  const c = category(id);
  const b = budget(s, id, more);
  const share = b.limit ? 1 / b.limit : 0;
  return (
    <View>
      <Row lead={<Bead icon={c.icon} />} title={c.name} sub={sub ?? (onPress ? 'Category for your budget' : 'Counted in your budget')} right={onPress ? <Change /> : <View />} onPress={onPress} />
      {b.level === 'none' ? <Txt size={13.5} c={color.sub} style={{ paddingBottom: 14 }}>No budget for this category.</Txt> : (
        <View style={{ gap: 8, paddingBottom: 14 }}>
          <View style={{ flexDirection: 'row', justifyContent: 'space-between' }}>
            <Txt size={13} nums c={color.sub}>{`${money(b.spent)} of ${money(b.limit)}`}</Txt>
            <Txt size={13} nums w="semi" c={b.level === 'over' ? color.bad : b.level === 'ok' ? color.deep : color.warn}>{b.left < 0 ? `${money(-b.left)} over` : b.left === 0 ? 'Used up' : `${money(b.left)} left`}</Txt>
          </View>
          <Bar value={(b.spent - more) * share} more={more * share} tint={b.level === 'over' && !more ? color.red : color.deep} />
          {b.level === 'near' || b.level === 'full' ? <View style={{ paddingTop: 4 }}><Note kind="bell" action="See budget" onAction={() => go.to('BudgetCategory', { id })}>{b.level === 'full' ? `This uses the last of your ${c.name} budget.` : `${c.name} ${more ? 'reaches' : 'is at'} ${b.percent}% of your budget. ${money(b.left)} left this month.`}</Note></View> : null}
          {b.level === 'over' ? <View style={{ paddingTop: 4 }}><Note kind="bad" action="See budget" onAction={() => go.to('BudgetCategory', { id })}>{more ? `This goes ${money(-b.left)} over your ${c.name} budget. You can still pay.` : `You are ${money(-b.left)} over your ${c.name} budget this month.`}</Note></View> : null}
        </View>
      )}
    </View>
  );
}

export function CardSheet({ open, onClose, total, from, onPick, onCards }: { open: boolean; onClose: () => void; total: Minor; from: AccountId | null; onPick: (id: AccountId) => void; onCards: () => void }) {
  const s = useStore((x) => x);
  const [always, setAlways] = useState(false);
  const { seen } = useSeen();
  return (
    <Sheet open={open} onClose={onClose} title="Which card pays?" sub={`${money(total)} ETB`}>
      <Group>
        {payers(s).map((id) => {
          const off = !canPay(s, id);
          const low = usable(s, id) < total;
          return (
            <View key={id} style={{ opacity: off || low ? 0.5 : 1 }}>
              <Row lead={<CardThumb look={s.look[id]} />} title={nameOf(s, id)} tag={!s.ask && s.main === id} sub={off ? 'Payments are off' : `${accountOf(id).tail}, ${low ? 'not enough, ' : ''}${seen(id) ? money(usable(s, id)) : DOTS} to use`} right={<Radio on={from === id} />}
                onPress={off || low ? undefined : () => { tick(); onPick(id); if (always) set({ main: id, ask: false }); setAlways(false); onClose(); }} />
            </View>
          );
        })}
      </Group>
      <View style={{ flexDirection: 'row', alignItems: 'center', gap: 14, minHeight: 56 }}>
        <View style={{ flex: 1 }}><Txt w="semi" size={14.5}>Always pay from the card I choose</Txt><Txt size={13} c={color.sub}>It becomes your default card</Txt></View><Switch label="Always pay from the card I choose" value={always} onChange={setAlways} />
      </View>
      <Button kind="plain" icon="wallet-cards" label="My cards" onPress={onCards} />
    </Sheet>
  );
}

export function CategoryGrid({ value, onPick }: { value?: CategoryId; onPick: (id: CategoryId) => void }) {
  return (
    <View style={{ flexDirection: 'row', flexWrap: 'wrap', gap: 10 }}>
      {CATEGORIES.map((c) => {
        const on = value === c.id;
        return (
          <Tap key={c.id} onPress={() => { tick(); onPick(c.id); }} label={c.name} role="radio" state={{ selected: on }} style={{ width: '31%', flexGrow: 1, minHeight: 88, borderRadius: 18, borderWidth: on ? 2 : 1.5, borderColor: on ? color.deep : '#DDE3F0', backgroundColor: on ? '#F1F5FF' : color.white, alignItems: 'center', justifyContent: 'center', gap: 6 }}>
            <Icon name={c.icon} size={32} /><Txt size={13} w="semi">{c.name}</Txt>
          </Tap>
        );
      })}
    </View>
  );
}
export function CategorySheet({ open, onClose, value, onPick, onBudgets }: { open: boolean; onClose: () => void; value?: CategoryId; onPick: (id: CategoryId) => void; onBudgets: () => void }) {
  const month = getState().limits;
  return (
    <Sheet open={open} onClose={onClose} title="What is it for?" sub="The amount counts in this budget">
      <CategoryGrid value={value} onPick={(id) => { onPick(id); onClose(); }} />
      {Object.values(month).some(Boolean) ? <Button kind="plain" icon="gauge" label="My budgets" onPress={onBudgets} /> : <Button kind="plain" label="Set a budget" onPress={onBudgets} />}
    </Sheet>
  );
}
export const OnHold = () => <Chip tone="wait">On hold</Chip>;
