import React, { useState } from 'react';
import { TextInput, View } from 'react-native';
import { typedMoney } from '@binas/format';
import { t } from '@binas/languages';
import { Bar, Bead, Button, Card, CardThumb, DOTS, Group, Icon, Note, Radio, Row, Sheet, Switch, Tap, Txt, color, displayScale, font, tick } from '@binas/ui-mobile';
import type { Budget, Budgets, PayCategory } from '../../data/server';
import { useMine } from '../../data/mine';
import { mine } from '../../data/session';
import { useSeen } from '../../data/store';
import { useGo } from '../../navigation/go';
import { saveCards, useCards, type Own } from '../accounts/cards';
import { addAmounts, amountText, isZero, less, percentOf, plainAmount, reaches, useWork } from '../say';
import { lookOf } from '../words';
import { CATEGORIES, category } from './words';
import { failed } from '../loaded';

/** The large amount of a payment. */
export function Amount({ currency, value, onChange, hint, chips }: { currency: string; value: string; onChange: (t: string) => void; hint?: string; chips?: number[] }) {
  return (
    <View style={{ gap: 12 }}>
      <Card style={{ alignItems: 'center', gap: 4 }}>
        <Txt size={14} c={color.sub}>{t('Amount, {currency}', { currency })}</Txt>
        <TextInput value={value} onChangeText={(x) => onChange(typedMoney(x))} placeholder="0.00" placeholderTextColor="#6B7794" keyboardType="decimal-pad" accessibilityLabel={t('Amount')} selectionColor={color.deep} maxLength={16}
          style={{ alignSelf: 'stretch', textAlign: 'center', fontFamily: font.display, fontSize: 44 * displayScale(), color: color.ink, paddingVertical: 4, includeFontPadding: false, outlineStyle: 'none' } as object} />
        {hint ? <Txt size={13.5} center c={color.sub}>{hint}</Txt> : null}
      </Card>
      {chips ? (
        <View style={{ flexDirection: 'row', gap: 8, flexWrap: 'wrap' }} accessibilityRole="radiogroup">
          {chips.map((c) => { const on = plainAmount(value) === String(c); return <Tap key={c} onPress={() => { tick(); onChange(typedMoney(String(c))); }} label={typedMoney(String(c))} role="radio" state={{ checked: on }} style={{ flexGrow: 1, minHeight: 44, paddingHorizontal: 12, borderRadius: 99, borderWidth: 1, borderColor: on ? color.night : color.pill, backgroundColor: on ? color.night : color.white, alignItems: 'center', justifyContent: 'center' }}><Txt size={14.5} w="semi" nums c={on ? color.white : color.ink}>{typedMoney(String(c))}</Txt></Tap>; })}
        </View>
      ) : null}
    </View>
  );
}

const Change = () => <View style={{ flexDirection: 'row', alignItems: 'center', gap: 3 }}><Txt size={14} w="semi" c={color.deep}>{t('Change')}</Txt><Icon name="chevron-right" size={16} /></View>;

/** Which card pays. It starts with the one that pays by itself. Without one, nothing is chosen before the client does it. */
export function usePayer(start?: string) {
  const { cards, own, error } = useCards();
  const [chosen, setChosen] = useState(start);
  const can = own.filter((a) => a.kind === 'savings' && a.state === 'active' && a.card?.pays);
  const from = can.find((a) => a.id === (chosen ?? cards.data?.default_id));
  return { items: cards.data?.items ?? [], can, from, pick: setChosen, lost: !!cards.data?.lost, error, again: cards.again };
}
export type Payer = ReturnType<typeof usePayer>;

/** The card that pays. `need` is the amount with its fee, as far as it is known. A card that has less never changes by itself. */
export function PayFrom({ payer, need, onPick }: { payer: Payer; need: string; onPick?: (id: string) => void }) {
  const go = useGo();
  const { seen } = useSeen();
  const [open, setOpen] = useState(false);
  const [always, setAlways] = useState(false);
  const w = useWork();
  const { from, can } = payer;
  const free = (a: Own) => t('Can use {amount}', { amount: seen(a.id) ? amountText(a.free) : DOTS });
  const low = (a: Own) => less(a.free, need || '0');
  const choose = (a: Own) => w.run(async () => {
    tick();
    if (always) { await saveCards(payer.items, a.id); await payer.again(); }
    setAlways(false);
    setOpen(false);
    (onPick ?? payer.pick)(a.id);
  });
  return (
    <View style={{ gap: 12 }}>
      {payer.lost ? <Note kind="warn" action={t('My cards')} onAction={() => go.to('Cards')}>{t('The card that paid by itself cannot be used any more. Choose another one.')}</Note> : null}
      <Group><Row lead={<CardThumb look={from ? lookOf(from, can) : 'Pearl'} plus={!from} />} title={from ? from.product : t('Choose a card')} sub={from ? `${from.number}, ${free(from)}` : t('Nothing is paid before you choose one')} right={<Change />} onPress={() => setOpen(true)} /></Group>
      {from && low(from) ? <Note kind="bad">{t('Not enough on {name}. Choose another card.', { name: from.product })}</Note> : null}
      <Sheet open={open} onClose={() => setOpen(false)} title={t('Which card pays?')} sub={need && !isZero(need) ? amountText(need) : undefined}>
        {can.length ? <Group>{can.map((a) => <Row key={a.id} lead={<CardThumb look={lookOf(a, can)} />} title={a.product} sub={`${a.number}, ${low(a) ? t('Not enough') : free(a)}`} right={<Radio on={from?.id === a.id} />} onPress={low(a) ? undefined : () => choose(a)} />)}</Group> : <Note>{t('No card can pay. Look under My cards whether payments are on.')}</Note>}
        {can.some((a) => a.card?.may_pay) ? <View style={{ flexDirection: 'row', alignItems: 'center', gap: 14, minHeight: 56 }}><View style={{ flex: 1 }}><Txt w="semi" size={14.5}>{t('Always pay from the card I choose')}</Txt><Txt size={13} c={color.sub}>{t('It pays by itself after your PIN')}</Txt></View><Switch label={t('Always pay from the card I choose')} value={always} onChange={setAlways} /></View> : null}
        {failed(w.error)}
        <Button kind="plain" icon="wallet-cards" label={t('My cards')} onPress={() => { setOpen(false); go.to('Cards'); }} />
      </Sheet>
    </View>
  );
}

export const useBudgets = (month?: string) => useMine<Budgets>(`/budgets${month ? `?month=${month}` : ''}`);

/** What a budget looks like with one payment more. */
export function budgetNow(b: Budget | undefined, more = '0') {
  if (!b?.limit || !b.level) return null;
  const spent = addAmounts([b.spent, more]);
  const left = addAmounts([b.limit, `-${spent}`]);
  return {
    spent, left, limit: b.limit, percent: percentOf(spent, b.limit), over: left.startsWith('-'), full: reaches(spent, b.limit, 100), near: reaches(spent, b.limit, b.level),
    /** This payment goes past the level or the limit. */
    passes: !isZero(more) && ((reaches(spent, b.limit, b.level) && !reaches(b.spent, b.limit, b.level)) || (reaches(spent, b.limit, 100) && !reaches(b.spent, b.limit, 100)) || less(b.limit, spent)),
  };
}
export const plus = (amount: string) => amount.replace('-', '');

/** The category of a payment with its budget. `more` is a payment that is not counted yet. */
export function CategoryRow({ id, budgets, more, onPick }: { id: PayCategory; budgets?: Budgets; more?: string; onPick: (id: PayCategory) => void }) {
  const go = useGo();
  const [open, setOpen] = useState(false);
  const c = category(id);
  const b = budgetNow(budgets?.items.find((x) => x.category === id), more);
  const before = b && more ? percentOf(addAmounts([b.spent, `-${more}`]), b.limit) : b?.percent ?? 0;
  return (
    <Card pad={0} style={{ paddingHorizontal: 16, paddingVertical: 2 }}>
      <Row lead={<Bead icon={c.icon} />} title={c.name()} sub={t('What it is for. Only you see this.')} right={<Change />} onPress={() => setOpen(true)} />
      {b ? (
        <View style={{ gap: 8, paddingBottom: 14 }}>
          <View style={{ flexDirection: 'row', justifyContent: 'space-between', gap: 10 }}>
            <Txt size={13} nums c={color.sub}>{t('{spent} of {limit}', { spent: amountText(b.spent), limit: amountText(b.limit) })}</Txt>
            <Txt size={13} nums w="semi" c={b.over ? color.bad : b.near ? color.warn : color.deep}>{leftText(b)}</Txt>
          </View>
          <Bar value={before / 100} more={(b.percent - before) / 100} tint={b.over && !more ? color.red : color.deep} />
          {more && b.passes ? <Note kind={b.over ? 'bad' : 'bell'} action={t('See the budget')} onAction={() => go.to('BudgetPage', { id })}>{b.over ? t('This goes {amount} over your budget for {name}. You can still pay.', { amount: amountText(plus(b.left)), name: c.name() }) : t('With this payment {percent}% of your budget for {name} is used.', { percent: b.percent, name: c.name() })}</Note> : null}
        </View>
      ) : null}
      <Sheet open={open} onClose={() => setOpen(false)} title={t('What is it for?')} sub={t('The amount counts in this budget')}>
        <CategoryGrid value={id} onPick={(x) => { setOpen(false); onPick(x); }} />
      </Sheet>
    </Card>
  );
}
export const leftText = (b: NonNullable<ReturnType<typeof budgetNow>>) => (b.over ? t('{amount} over', { amount: amountText(plus(b.left)) }) : b.full ? t('Used up') : t('{amount} left', { amount: amountText(b.left) }));

export function CategoryGrid({ value, onPick }: { value?: PayCategory; onPick: (id: PayCategory) => void }) {
  return (
    <View style={{ flexDirection: 'row', flexWrap: 'wrap', gap: 10 }} accessibilityRole="radiogroup">
      {CATEGORIES.map((c) => {
        const on = value === c.id;
        return (
          <Tap key={c.id} onPress={() => { tick(); onPick(c.id); }} label={c.name()} role="radio" state={{ checked: on }} style={{ width: '30%', flexGrow: 1, minHeight: 88, borderRadius: 18, borderWidth: on ? 2 : 1.5, borderColor: on ? color.deep : color.line, backgroundColor: on ? color.tint : color.white, alignItems: 'center', justifyContent: 'center', gap: 6, padding: 6 }}>
            <Icon name={c.icon} size={32} /><Txt size={13} w="semi" center>{c.name()}</Txt>
          </Tap>
        );
      })}
    </View>
  );
}
export const setCategory = (payment: string, id: PayCategory) => mine('PUT', `/payments/${payment}/category`, { category: id });
