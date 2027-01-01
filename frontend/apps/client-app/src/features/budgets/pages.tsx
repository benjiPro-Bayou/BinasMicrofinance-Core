import React, { useState } from 'react';
import { View } from 'react-native';
import { addMonths, typedMoney } from '@binas/format';
import { t } from '@binas/languages';
import { Bar, Bead, Button, Buttons, Check, DOTS, Eye, Field, Figure, FormCard, Group, H, P, Panel, Row, Screen, Select, Tabs, Tap, Txt, color, tick } from '@binas/ui-mobile';
import type { Budget as Item, Budgets, Input, Payments } from '../../data/server';
import { useMine } from '../../data/mine';
import { mine } from '../../data/session';
import { useSeen } from '../../data/store';
import { useGo, useParams } from '../../navigation/go';
import { failed, Go, loaded } from '../loaded';
import { PaymentRows } from '../pay/pages';
import { budgetNow, leftText, plus, useBudgets } from '../pay/parts';
import { category } from '../pay/words';
import { addAmounts, amountText, isZero, monthText, percentOf, plainAmount, useWork } from '../say';

const all = (list: Item[], what: 'spent' | 'limit') => addAmounts(['0.00', ...list.map((b) => b[what] ?? '0.00')]);

/** The budgets of one month. Amounts are hidden until the client opens them. */
function Lines({ of, on }: { of: Budgets; on: boolean }) {
  const go = useGo();
  const some = of.items.filter((b) => b.limit);
  const show = (x: string) => (on ? x : DOTS);
  return some.length ? (
    <Group>
      {some.map((x) => {
        const c = category(x.category);
        const b = budgetNow(x)!;
        const tint = b.over ? color.red : b.near ? color.amber : color.deep;
        return (
          <Tap key={x.category} onPress={() => go.to('BudgetPage', { id: x.category })} label={t('{name}, {percent}% used', { name: c.name(), percent: b.percent })} to={0.985} style={{ flexDirection: 'row', gap: 14, alignItems: 'center', paddingVertical: 14 }}>
            <Bead icon={c.icon} />
            <View style={{ flex: 1, gap: 7 }}>
              <View style={{ flexDirection: 'row', justifyContent: 'space-between', gap: 8 }}><Txt w="semi">{c.name()}</Txt><Txt size={13.5} w="medium" nums c={b.over ? color.red : color.sub}>{on ? leftText(b) : `${b.percent}%`}</Txt></View>
              <Bar value={Math.min(1, b.percent / 100)} tint={tint} height={6} />
              <Txt size={13} nums c={color.sub}>{t('{spent} of {limit}', { spent: show(amountText(x.spent)), limit: show(amountText(b.limit)) })}</Txt>
            </View>
          </Tap>
        );
      })}
    </Group>
  ) : <P center>{t('There is no budget in this month.')}</P>;
}

export function Budget() {
  const go = useGo();
  const now = useBudgets();
  const [tab, setTab] = useState<'now' | 'past'>('now');
  const [back, setBack] = useState(1);
  const month = now.data ? addMonths(now.data.month, -back) : undefined;
  const past = useBudgets(tab === 'past' ? month : undefined);
  const { seen, flip } = useSeen();
  const on = seen('budget');
  const show = (x: string) => (on ? amountText(x) : DOTS);
  const some = now.data?.items.filter((b) => b.limit) ?? [];
  const limit = all(some, 'limit');
  const spent = all(some, 'spent');
  const left = addAmounts([limit, `-${spent}`]);
  return (
    <Screen title={t('Budget')} onBack={go.back} hero={now.data ? <View style={{ gap: 16 }}><Figure label={some.length ? left.startsWith('-') ? t('Over in {month}, {currency}', { month: monthText(now.data.month), currency: now.data.currency }) : t('Left in {month}, {currency}', { month: monthText(now.data.month), currency: now.data.currency }) : t('Spent in {month}, {currency}', { month: monthText(now.data.month), currency: now.data.currency })} value={show(some.length ? plus(left) : all(now.data.items, 'spent'))} eye={<Eye on={on} of={t('the amounts of the budget')} tone="onDark" onPress={() => flip('budget')} />} facts={some.length ? [[t('Budget'), show(limit)], [t('Spent'), show(spent)]] : []} />{some.length ? <Bar dark tint={color.gold} value={Math.min(1, percentOf(spent, limit) / 100)} /> : null}</View> : undefined}>
      <Tabs value={tab} onChange={setTab} items={[['now', t('This month')], ['past', t('Past months')]]} />
      <Panel id={tab}>
        {tab === 'now' ? loaded(now, (d) => {
          const none = d.items.filter((b) => !b.limit);
          return (
            <>
              {some.length ? <Lines of={d} on={on} /> : <P>{t('Choose how much you want to spend for something in a month. We tell you before it is used up. A budget never stops a payment.')}</P>}
              {none.length ? <><H>{t('No budget yet')}</H><Group>{none.map((b) => { const c = category(b.category); return <Row key={b.category} icon={c.icon} title={c.name()} sub={t('{amount} spent', { amount: show(b.spent) })} right={<Txt size={14.5} w="semi" c={color.deep}>{t('Set')}</Txt>} onPress={() => go.to('BudgetPage', { id: b.category })} />; })}</Group></> : null}
              <P>{t('Payments from the app and their fees count. Money between your own accounts, loan payments, exchange and cash do not.')}</P>
            </>
          );
        }) : month ? (
          <>
            <Select label={t('Month')} value={String(back)} onChange={(x) => setBack(Number(x))} options={Array.from({ length: 11 }, (_, n) => ({ id: String(n + 1), label: monthText(addMonths(now.data!.month, -n - 1)) }))} />
            {loaded(past, (d) => <><Lines of={d} on={on} /><P>{t('{amount} spent in all', { amount: show(all(d.items, 'spent')) })}</P></>)}
          </>
        ) : null}
      </Panel>
    </Screen>
  );
}

export function BudgetPage() {
  const go = useGo();
  const { id } = useParams('BudgetPage');
  const page = useBudgets();
  const c = category(id);
  const b = page.data?.items.find((x) => x.category === id);
  const now = budgetNow(b);
  const { seen, flip } = useSeen();
  const on = seen('budget');
  const show = (x: string) => (on ? amountText(x) : DOTS);
  const [tab, setTab] = useState<'pay' | 'change'>();
  const at = tab ?? (b && !b.limit ? 'change' : 'pay');
  const d = page.data;
  return (
    <Screen title={c.name()} onBack={go.back} hero={d && b ? <View style={{ gap: 16 }}><Figure label={!now ? t('Spent in {month}, {currency}', { month: monthText(d.month), currency: d.currency }) : now.over ? t('Over in {month}, {currency}', { month: monthText(d.month), currency: d.currency }) : t('Left in {month}, {currency}', { month: monthText(d.month), currency: d.currency })} value={show(now ? plus(now.left) : b.spent)} eye={<Eye on={on} of={t('the amounts of the budget')} tone="onDark" onPress={() => flip('budget')} />} facts={[[t('Budget'), now ? show(now.limit) : t('None')], [t('Spent'), show(b.spent)]]} />{now ? <Bar dark value={Math.min(1, now.percent / 100)} tint={now.over ? '#FF9B8C' : now.near ? color.gold : color.white} /> : null}</View> : undefined}>
      {loaded(page, (x) => (
        <>
          <Tabs value={at} onChange={setTab} items={[['pay', t('Payments')], ['change', b?.limit ? t('Change the budget') : t('Set a budget')]]} />
          <Panel id={at}>{at === 'pay' ? <Paid month={x.month} id={id} on={on} /> : <Change key={`${b?.limit}`} of={b!} currency={x.currency} done={async () => { await page.again(); setTab('pay'); }} />}</Panel>
        </>
      ))}
    </Screen>
  );
}
function Paid({ month, id, on }: { month: string; id: Item['category']; on: boolean }) {
  const page = useMine<Payments>(`/payments?month=${month}`);
  return loaded(page, ({ items }) => {
    const some = items.filter((r) => r.category === id);
    return <>{some.length ? <PaymentRows rows={some} seen={on} /> : <P center>{t('Nothing here yet.')}</P>}<P>{t('Is a payment in the wrong place? Open it and change what it was for.')}</P></>;
  });
}
function Change({ of: b, currency, done }: { of: Item; currency: string; done: () => Promise<void> }) {
  const w = useWork();
  const [text, setText] = useState(b.limit ? typedMoney(b.limit) : '');
  const [level, setLevel] = useState(b.level ?? 80);
  const [same, setSame] = useState(b.limit ? b.repeats : true);
  const limit = plainAmount(text);
  const save = (input: Omit<Input['budget'], 'category'>) => w.run(async () => { await mine('PUT', '/budgets', { category: b.category, ...input } satisfies Input['budget']); await done(); });
  return (
    <>
      <FormCard>
        <Field need label={t('Limit in a month, {currency}', { currency })} value={text} onChange={(x) => setText(typedMoney(x))} keys="decimal-pad" />
        <View style={{ gap: 9 }}>
          <Txt size={13.5} w="semi">{t('Tell me when so much is used')}</Txt>
          <View style={{ flexDirection: 'row', gap: 8 }} accessibilityRole="radiogroup">{[50, 80, 90].map((n) => <Tap key={n} onPress={() => { tick(); setLevel(n); }} role="radio" state={{ checked: n === level }} label={`${n}%`} style={{ flex: 1, minHeight: 46, borderRadius: 99, borderWidth: 1, borderColor: n === level ? color.night : color.pill, backgroundColor: n === level ? color.night : color.white, alignItems: 'center', justifyContent: 'center' }}><Txt size={14.5} w="semi" c={n === level ? color.white : color.ink}>{`${n}%`}</Txt></Tap>)}</View>
          <Txt size={13} c={color.sub}>{t('We tell you again when all of it is used. The message shows no amount.')}</Txt>
        </View>
        <Check label={t('The same limit every month')} value={same} onChange={setSame} />
      </FormCard>
      {failed(w.error)}
      <Buttons>
        <Go label={t('Save')} busy={w.busy} off={!limit || isZero(limit)} onPress={() => void save({ limit, level: level as 50 | 80 | 90, repeats: same })} />
        {b.limit ? <Button kind="danger" label={t('Remove this budget')} disabled={w.busy} onPress={() => void save({})} /> : null}
      </Buttons>
      <P>{t('A budget never stops a payment. It only tells you.')}</P>
    </>
  );
}
