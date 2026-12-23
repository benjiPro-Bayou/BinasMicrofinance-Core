import React, { useState } from 'react';
import { View } from 'react-native';
import { money, parseMoney, shortDay, typedMoney } from '@binas/format';
import { Bar, Bead, Button, Buttons, Card, Check, Field, Figure, FormCard, Group, H, Icon, Mark, MoneyTxt, P, Panel, Row, Screen, Tabs, Tap, TextLink, Txt, color, tick, Big } from '@binas/ui-mobile';
import { CATEGORIES, category, type CategoryId } from '../../data/sample';
import { budget, budgetTotals, set, setSetting, spent, useStore } from '../../data/store';
import { useGo, useParams } from '../../navigation/go';
import { CategoryGrid } from '../payments/PaySheets';

export function Budget() {
  const go = useGo();
  const s = useStore((x) => x);
  const [tab, setTab] = useState<'now' | 'past'>('now');
  const t = budgetTotals(s);
  const left = t.limit - t.spent;
  const yes = CATEGORIES.filter((c) => s.limits[c.id]);
  const no = CATEGORIES.filter((c) => !s.limits[c.id]);
  return (
    <Screen title="Budget" onBack={go.back} actions={[{ icon: 'bell', label: 'Reminders', onPress: () => go.to('BudgetAlerts') }]} hero={<View style={{ gap: 16 }}><Figure label={left < 0 ? 'Over in December, ETB' : 'Left in December, ETB'} value={<MoneyTxt w="display" size={42} c={color.white} value={Math.abs(left)} />} facts={[['Budget', money(t.limit)], ['Spent', money(t.spent)]]} /><Bar dark tint={color.gold} value={t.limit ? t.spent / t.limit : 0} /></View>}>
      <Tabs value={tab} onChange={setTab} items={[['now', 'This month'], ['past', 'Past months']]} />
      <Panel id={tab}>
        {tab === 'now' ? (
          <>
            <Group>
              {yes.map((c) => {
                const b = budget(s, c.id);
                const hot = b.level !== 'ok';
                return (
                  <Tap key={c.id} onPress={() => go.to('BudgetCategory', { id: c.id })} label={`${c.name}, ${b.percent}% used`} to={0.985} style={{ flexDirection: 'row', gap: 14, alignItems: 'center', paddingVertical: 14 }}>
                    <Bead icon={c.icon} />
                    <View style={{ flex: 1, gap: 7 }}>
                      <View style={{ flexDirection: 'row', justifyContent: 'space-between' }}><Txt w="semi">{c.name}</Txt><Txt size={13.5} w="medium" nums c={b.level === 'over' ? color.red : hot ? color.amber : color.sub}>{b.left < 0 ? `${money(-b.left)} over` : b.left === 0 ? 'Used up' : `${money(b.left)} left`}</Txt></View>
                      <Bar value={b.spent / b.limit} tint={b.level === 'over' ? color.red : hot ? color.amber : color.deep} height={6} />
                      <Txt size={13} nums c={color.sub}>{`${money(b.spent)} of ${money(b.limit)}`}</Txt>
                    </View>
                  </Tap>
                );
              })}
            </Group>
            <Button icon="plus" label="Set a budget" onPress={() => go.to('BudgetNew')} />
            {no.length ? <><H>No budget yet</H><Group>{no.map((c) => <Row key={c.id} icon={c.icon} title={c.name} sub={`${money(spent(s, c.id))} spent, no budget`} right={<Txt size={14.5} w="semi" c={color.deep}>Set</Txt>} onPress={() => go.to('BudgetNew', { id: c.id })} />)}</Group></> : null}
            <P>Moves between your own cards, loan payments, exchange and cash do not count.</P>
          </>
        ) : (
          <Group>{([['November 2026', 18120, 19000], ['October 2026', 19640, 19000], ['September 2026', 17300, 18000]] as const).map(([m, a, b]) => <View key={m} style={{ paddingVertical: 14, gap: 7 }}><View style={{ flexDirection: 'row', justifyContent: 'space-between' }}><Txt w="semi">{m}</Txt><Txt size={13.5} w="medium" nums c={a > b ? color.red : color.sub}>{a > b ? `${money((a - b) * 100)} over` : `${money((b - a) * 100)} left`}</Txt></View><Bar value={a / b} tint={a > b ? color.red : color.deep} height={6} /><Txt size={13} nums c={color.sub}>{`${money(a * 100)} of ${money(b * 100)}`}</Txt></View>)}</Group>
        )}
      </Panel>
    </Screen>
  );
}
function Remind({ value, onChange, limit }: { value: number; onChange: (n: number) => void; limit: number }) {
  return (
    <View style={{ gap: 9 }}>
      <Txt size={13.5} w="semi">Remind me at</Txt>
      <View style={{ flexDirection: 'row', gap: 8 }}>{[50, 80, 90].map((n) => <Tap key={n} onPress={() => { tick(); onChange(n); }} role="radio" state={{ selected: n === value }} label={`${n}%`} style={{ flex: 1, minHeight: 46, borderRadius: 99, borderWidth: 1, borderColor: n === value ? color.night : '#D5DDEE', backgroundColor: n === value ? color.night : color.white, alignItems: 'center', justifyContent: 'center' }}><Txt size={14.5} w="semi" c={n === value ? color.white : color.ink}>{`${n}%`}</Txt></Tap>)}</View>
      <Txt size={13} nums c={color.sub}>{`We tell you at ${money(Math.trunc((limit * value) / 100))}, and again at ${money(limit)}.`}</Txt>
    </View>
  );
}
export function BudgetCategory() {
  const go = useGo();
  const { id } = useParams('BudgetCategory');
  const s = useStore((x) => x);
  const c = category(id);
  const b = budget(s, id);
  const [tab, setTab] = useState<'pay' | 'change'>('pay');
  const [text, setText] = useState(typedMoney(money(s.limits[id])));
  const [at, setAt] = useState(s.remind[id] ?? 80);
  const lines = s.lines.filter((l) => l.category === id && l.amount < 0 && l.day.startsWith('2026-12'));
  const limit = parseMoney(text);
  return (
    <Screen title={`${c.name} budget`} onBack={go.back} hero={<View style={{ gap: 16 }}><View style={{ alignItems: 'center' }}><Bead icon={c.icon} size={50} /></View><Figure label={!b.limit ? 'Spent in December, ETB' : b.left < 0 ? 'Over in December, ETB' : 'Left in December, ETB'} value={<MoneyTxt w="display" size={42} c={color.white} value={b.limit ? Math.abs(b.left) : b.spent} />} facts={[['Budget', b.limit ? money(b.limit) : 'None'], ['Spent', money(b.spent)]]} />{b.limit ? <Bar dark value={b.spent / b.limit} tint={b.level === 'over' ? '#FF9B8C' : b.level === 'ok' ? color.white : color.gold} /> : null}</View>}>
      <Tabs value={tab} onChange={setTab} items={[['pay', 'Payments'], ['change', 'Change budget']]} />
      <Panel id={tab}>
        {tab === 'pay' ? <>{lines.length ? <Group>{lines.map((l) => <Row key={l.id} icon={l.icon} title={l.title} sub={shortDay(l.day)} value={money(-l.amount)} onPress={() => go.to('Line', { id: l.id })} />)}</Group> : <P center>Nothing yet this month.</P>}<P>A payment in the wrong category? Tap it and change the category.</P></> : (
          <><FormCard><Field label="Limit each month, ETB" value={text} onChange={(t) => setText(typedMoney(t))} keys="decimal-pad" /><Remind value={at} onChange={setAt} limit={limit} /></FormCard><Buttons><Button label="Save" disabled={!limit} onPress={() => { set({ limits: { ...s.limits, [id]: limit }, remind: { ...s.remind, [id]: at } }); setTab('pay'); }} />{b.limit ? <Button kind="danger" label="Remove this budget" onPress={() => { set({ limits: { ...s.limits, [id]: 0 } }); go.back(); }} /> : null}</Buttons></>
        )}
      </Panel>
    </Screen>
  );
}
export function BudgetNew() {
  const go = useGo();
  const p = useParams('BudgetNew');
  const s = useStore((x) => x);
  const [id, setId] = useState<CategoryId>(p.id ?? 'fun');
  const [text, setText] = useState('1,000');
  const [at, setAt] = useState(80);
  const [same, setSame] = useState(true);
  const limit = parseMoney(text);
  return (
    <Screen title="Set a budget" onBack={go.back}>
      <H>What is it for?</H>
      <CategoryGrid value={id} onPick={setId} />
      <FormCard><Field label="Limit each month, ETB" value={text} onChange={(t) => setText(typedMoney(t))} keys="decimal-pad" hint={`${category(id).name}: ${money(category(id).average)} a month on average, last 3 months`} /><Remind value={at} onChange={setAt} limit={limit} /></FormCard>
      <Card pad={8} style={{ paddingHorizontal: 18 }}><Check label="Same limit every month" value={same} onChange={setSame} /><Check label="Tell me by SMS too" value={s.settings.sms} onChange={(sms) => setSetting({ sms })} /></Card>
      <Button label="Save budget" disabled={!limit} onPress={() => { set({ limits: { ...s.limits, [id]: limit }, remind: { ...s.remind, [id]: at } }); go.swap('BudgetCategory', { id }); }} />
      <P>A budget never stops a payment. It only tells you.</P>
    </Screen>
  );
}
export function BudgetAlerts() {
  const go = useGo();
  const s = useStore((x) => x);
  const live = CATEGORIES.map((c) => ({ c, b: budget(s, c.id) })).filter((x) => ['near', 'full', 'over'].includes(x.b.level)).sort((x, y) => y.b.percent - x.b.percent);
  return (
    <Screen title="Reminders" onBack={go.back}>
      {live.length ? live.map(({ c, b }) => (
        <Card key={c.id} style={{ gap: 14 }}>
          <View style={{ flexDirection: 'row', gap: 12, alignItems: 'center', backgroundColor: color.night, borderRadius: 16, padding: 14 }}><View style={{ width: 40, height: 40, borderRadius: 11, borderWidth: 1, borderColor: 'rgba(235,217,176,0.6)', alignItems: 'center', justifyContent: 'center' }}><Mark size={22} /></View><View style={{ flex: 1 }}><Txt size={12.5} c={color.onDark}>Binas Core</Txt><Txt size={14} w="medium" c={color.white}>{b.level === 'over' ? `You are over your ${c.name} budget.` : b.level === 'full' ? `Your ${c.name} budget is used up.` : `Your ${c.name} budget is close to its limit.`}</Txt></View></View>
          <Big value={b.level === 'over' ? `${money(-b.left)} over` : b.level === 'full' ? 'Used up' : `${c.name} is at ${b.percent}%`}><Txt size={14} nums c={color.sub} center>{`You spent ${money(b.spent)} of ${money(b.limit)}. ${b.left > 0 ? `You have ${money(b.left)} left until 31 December.` : 'You can still pay. The new month starts on 1 January.'}`}</Txt></Big>
          <Bar value={b.spent / b.limit} tint={b.level === 'over' ? color.red : color.amber} />
          <Button kind="plain" label="See this budget" onPress={() => go.to('BudgetCategory', { id: c.id })} />
        </Card>
      )) : <Card style={{ alignItems: 'center', gap: 8 }}><Icon name="bell" size={44} /><Txt w="display" size={20}>All budgets are fine</Txt></Card>}
      <P>The message on the locked phone never shows an amount.</P>
      <TextLink onPress={() => go.to('Budget')}>Change my limits</TextLink>
    </Screen>
  );
}
